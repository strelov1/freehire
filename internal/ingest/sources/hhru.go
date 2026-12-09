package sources

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// hh adapts hh.ru (HeadHunter), Russia's largest job board. It aggregates postings from many
// companies (company per posting), enumerated by professional_role id carried as the board file
// entry's board. Its public search API is IP-blocklisted from datacenter egress, so the crawl
// reads the server-rendered search page and decodes the vacancy list from its embedded
// client-hydration state (a <template id="HH-Lux-InitialState"> JSON blob). The list carries every
// field except the description, which — like nofluffjobs — is hydrated per posting from
// the vacancy page's JobPosting ld+json, and only for postings the catalogue does not already have
// (HydratingSource.FetchNew). Multi-company, board-based.
//
// Caveat: HH-Lux-InitialState is a frontend detail, not a documented API, so a hh.ru frontend
// change can move the vacancy list within it.
//
// Listing and detail use separate transports (http, detailHTTP): detail pages sit behind
// DDoS-Guard (see scraplingtier.go's hh entry). With SCRAPLING_FETCH_URL set, ApplyScraplingEgress
// moves detail onto the Scrapling tier while listing stays on a plain client; without it, NewHH
// gives both fields the same client.
type hh struct {
	http       HTMLGetter // listing (search) pages
	detailHTTP HTMLGetter // per-vacancy detail pages
	details    *hhDetailRun
}

// NewHH builds the hh.ru adapter over one shared HTML-getter client for both listing and detail.
func NewHH(c HTMLGetter) Source { return NewHHWithDetailGetter(c, c) }

// NewHHWithDetailGetter builds the hh.ru adapter with listing and detail on separate transports.
// The detail getter must already be paced (pacedHHDetail): the run budget below bounds how many
// pages a run reads, not how fast.
func NewHHWithDetailGetter(listing, detail HTMLGetter) Source {
	return hh{http: listing, detailHTTP: detail, details: &hhDetailRun{budget: hhDetailRunBudget}}
}

// hh.ru answers a burst of vacancy pages with a captcha redirect for every later request from the
// IP: on 2026-12-08 a run with 20 freshly added roles got 79 pages and then ~16k captchas at
// ~37 requests/s, where the usual 5–70 pages a run had always been served. The limit is unknown, so
// the pace is far below the refused one.
const (
	hhDetailInterval = 2 * time.Second
	hhDetailBurst    = 1
)

// pacedHHDetail paces the vacancy-page getter; one limiter is shared by every role of the run.
func pacedHHDetail(c HTMLGetter) HTMLGetter {
	return pacedHTMLGetter(c, hhDetailInterval, hhDetailBurst)
}

const (
	// hhDetailRunBudget caps the vacancy pages one run reads across all roles: at hhDetailInterval
	// it is 20 minutes of a 50-minute run. New postings past it wait for a later run, so a newly
	// added role accretes over several runs instead of arriving as one burst.
	hhDetailRunBudget = 600
	// hhDetailMissLimit is how many vacancy pages in a row may come back without a posting before
	// the run stops asking. A captcha arrives as an ordinary 200 page, so a run of misses is the
	// only sign of it, and every further request would be answered alike.
	hhDetailMissLimit = 5
)

// hhDetailRun is the detail-hydration state shared by every role of one run. cmd/ingest crawls
// one provider per process, so nothing carries a stop into the next run.
type hhDetailRun struct {
	budget int

	mu       sync.Mutex
	spent    int
	misses   int // consecutive
	stopped  bool
	deferred int
}

// hhDetailGrant is acquire's answer for one new posting.
type hhDetailGrant int

const (
	hhDetailGranted hhDetailGrant = iota
	hhDetailBudgetSpent
	hhDetailRunStopped
)

// acquire charges one vacancy page to the run, or says why it cannot: the run has stopped or the
// budget is spent. The posting is then deferred.
func (r *hhDetailRun) acquire() hhDetailGrant {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.stopped:
		r.deferred++
		return hhDetailRunStopped
	case r.spent >= r.budget:
		r.deferred++
		return hhDetailBudgetSpent
	}
	r.spent++
	return hhDetailGranted
}

// settle records whether an acquired page yielded a posting and stops the run after
// hhDetailMissLimit misses in a row.
func (r *hhDetailRun) settle(ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ok {
		r.misses = 0
		return
	}
	r.deferred++
	r.misses++
	if r.misses >= hhDetailMissLimit && !r.stopped {
		r.stopped = true
		log.Printf("hh: %d vacancy pages in a row carried no posting; deferring the rest of this run's hydration", r.misses)
	}
}

// report logs how the run's hydration stands once a role has been read.
func (r *hhDetailRun) report(role string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.deferred > 0 {
		log.Printf("hh: role %s read; this run has spent %d of %d vacancy pages and left %d new postings for a later run",
			role, r.spent, r.budget, r.deferred)
	}
}

func (hh) Provider() string { return "hh" }

// aggregator marks hh as a genuine multi-company aggregator: the same vacancy a company also
// posts on its own ATS appears here too, so the cross-source dedup pass prefers the first-party
// ATS copy over the hh.ru re-listing. Unlike the boardless aggregators hh still requires a board
// (professional_role id) to bound the crawl, so it is not boardless.
func (hh) Aggregator() {}

// hh reads each role as only its newest ~2000 postings of the last 7 days, so a live posting
// older than that is never listed again; cmd/liveness reads its archived flag off the page.
func (hh) LivenessProbed() {}

// hh deliberately does NOT implement fullBoardListing: hh.ru's search UI caps a query's reachable
// depth at ~2000 results regardless of a role's true count (see crawl), so the adapter cannot
// prove it reached a busy board's real end. Aged-out postings are closed by cmd/liveness (see
// cmd/liveness/hh.go).

const (
	hhSearchURL  = "https://hh.ru/search/vacancy"
	hhVacancyURL = "https://hh.ru/vacancy/"
	hhStateID    = "HH-Lux-InitialState"
	hhPageSize   = 100
	// hhWithinDays bounds each crawl to a recent-publish window; ordered newest-first this keeps
	// the walked set inside hh.ru's ~2000-result search depth cap and lets repeated runs converge.
	hhWithinDays = 7
	// hhMaxPages backstops the page loop at hh.ru's search depth cap (page*size ≤ ~2000).
	hhMaxPages = 2000 / hhPageSize
)

// hhState is the slice of the HH-Lux-InitialState blob the adapter reads: the vacancy list.
type hhState struct {
	VacancySearchResult struct {
		Vacancies []hhVacancy `json:"vacancies"`
	} `json:"vacancySearchResult"`
}

// hhVacancy is one search-result vacancy from the embedded state. It carries every field the
// adapter needs except the description, which is hydrated from the vacancy page.
type hhVacancy struct {
	VacancyID int64  `json:"vacancyId"`
	Name      string `json:"name"`
	IsAdv     bool   `json:"@isAdv"`
	Area      struct {
		Name string `json:"name"`
	} `json:"area"`
	Company struct {
		VisibleName string `json:"visibleName"`
		Name        string `json:"name"`
	} `json:"company"`
	Compensation hhCompensation `json:"compensation"`
	Employment   struct {
		Type string `json:"@type"`
	} `json:"employment"`
	WorkFormats []struct {
		Elements []string `json:"workFormatsElement"`
	} `json:"workFormats"`
	PublicationTime struct {
		Value string `json:"$"`
	} `json:"publicationTime"`
	Links struct {
		Desktop string `json:"desktop"`
	} `json:"links"`
}

// hhCompensation is the structured salary the list carries (the detail ld+json omits it). From/To
// are whole currency units; a bare {noCompensation:{}} leaves both nil (salary unstated).
type hhCompensation struct {
	From         *int64 `json:"from"`
	To           *int64 `json:"to"`
	CurrencyCode string `json:"currencyCode"`
	Gross        *bool  `json:"gross"`
}

// Fetch is the list-only crawl (no description) — the fallback for a non-hydrating pipeline.
func (s hh) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	postings, err := s.crawl(ctx, e)
	if err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(postings))
	for _, v := range postings {
		if job, ok := v.toJob(); ok {
			jobs = append(jobs, job)
		}
	}
	return jobs, nil
}

// FetchNew hydrates a posting's description from its vacancy page only for a posting the catalogue
// does not already have (seen); a seen posting yields the list-only job marked SeenRefresh, so the
// pipeline refreshes liveness without re-downloading the ~1 MB detail page or wiping the hydrated
// body.
//
// A new posting that gets no body — its page failed, the run's budget is spent, or the run stopped
// on a captcha — is DEFERRED rather than stored list-only: a stored row is seen and, since the
// salary paragraph alone makes its description non-empty, would never be hydrated again, while a
// deferred one is simply new on a later run. hh is not a fullBoardListing, so leaving it out closes
// nothing.
//
// A role that needed vacancy pages and read none of them fails, whether its own requests missed or
// an earlier role's misses had already stopped the run. A spent budget alone is not a failure.
func (s hh) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	postings, err := s.crawl(ctx, e)
	if err != nil {
		return nil, err
	}
	var asked, read atomic.Int64 // vacancy pages requested by this role, and those that carried a body
	var refused atomic.Int64     // new postings this role could not ask for because the run had stopped
	jobs := fetchDetails(postings, defaultDetailWorkers, func(v hhVacancy) (Job, bool) {
		base, ok := v.toJob()
		if !ok {
			return Job{}, false // unusable posting — dropped, as in Fetch
		}
		if seen(base.ExternalID) {
			base.SeenRefresh = true
			return base, true
		}
		switch s.details.acquire() {
		case hhDetailRunStopped:
			refused.Add(1)
			return Job{}, false
		case hhDetailBudgetSpent:
			return Job{}, false
		case hhDetailGranted:
		}
		asked.Add(1)
		body, ok := s.detail(ctx, base.URL)
		s.details.settle(ok)
		if !ok {
			return Job{}, false
		}
		read.Add(1)
		base.Description += body // base.Description is the salary paragraph (or "")
		return base, true
	})
	s.details.report(e.Board)
	if needed := asked.Load() + refused.Load(); needed > 0 && read.Load() == 0 {
		return nil, fmt.Errorf("hh: role %q needed %d vacancy pages and read none of them", e.Board, needed)
	}
	return jobs, nil
}

// crawl pages the search listing, decoding each page's embedded state, until a page yields no new
// vacancy or the depth cap is hit; it is the shared walk behind Fetch and FetchNew. Promoted (ad)
// vacancies are skipped: they are injected across searches regardless of the role filter. A later
// page failing to fetch or decode is a hard Fetch failure. Reaching hhMaxPages is deliberately
// NOT: hh.ru caps a query's reachable depth at ~2000 results (hhMaxPages == 2000/hhPageSize)
// however large the role is, so a busy role can exhaust the cap on every run and failing would
// fail that board each time. That is also why hh does not earn the fullBoardListing marker.
func (s hh) crawl(ctx context.Context, e CompanyEntry) ([]hhVacancy, error) {
	var out []hhVacancy
	seen := map[int64]bool{}
	for page := 0; page < hhMaxPages; page++ {
		root, err := s.http.GetHTML(ctx, s.searchURL(e.Board, page))
		if err != nil {
			return nil, fmt.Errorf("hh: search role %q page %d: %w", e.Board, page, err)
		}
		st, ok := hhStateOf(root)
		if !ok {
			return nil, fmt.Errorf("hh: search role %q page %d: no %s state", e.Board, page, hhStateID)
		}
		added := 0
		for _, v := range st.VacancySearchResult.Vacancies {
			if v.IsAdv || v.VacancyID == 0 || seen[v.VacancyID] {
				continue
			}
			seen[v.VacancyID] = true
			out = append(out, v)
			added++
		}
		if added == 0 { // empty page, or hh clamping ?page past its last page
			break
		}
	}
	return out, nil
}

// searchURL builds a professional_role search page, newest-first and bounded to the recent-publish
// window.
func (hh) searchURL(role string, page int) string {
	q := url.Values{}
	q.Set("professional_role", role)
	q.Set("items_on_page", strconv.Itoa(hhPageSize))
	q.Set("page", strconv.Itoa(page))
	q.Set("order_by", "publication_time")
	q.Set("period", strconv.Itoa(hhWithinDays))
	return hhSearchURL + "?" + q.Encode()
}

// toJob maps a listing vacancy to a Job, returning ok=false for an unusable posting (no id to key
// on, or no company which would break the company slug). The salary the list carries is folded into
// the description (Job has no salary field); the body is hydrated separately by FetchNew.
func (v hhVacancy) toJob() (Job, bool) {
	company := hhCompanyName(firstNonEmpty(v.Company.VisibleName, v.Company.Name))
	if v.VacancyID == 0 || company == "" {
		return Job{}, false
	}
	id := strconv.FormatInt(v.VacancyID, 10)
	jobURL := v.Links.Desktop
	if jobURL == "" {
		jobURL = hhVacancyURL + id
	}
	return Job{
		ExternalID:     id,
		URL:            jobURL,
		Title:          strings.TrimSpace(v.Name),
		Company:        company,
		Location:       strings.TrimSpace(v.Area.Name),
		Description:    v.salaryParagraph(),
		Remote:         v.workMode() == "remote",
		WorkMode:       v.workMode(),
		EmploymentType: hhEmploymentType(v.Employment.Type),
		PostedAt:       parseRFC3339(v.PublicationTime.Value),
	}, true
}

// hhCompanyName cleans an employer display name: hh.ru appends an employer's internal org-structure
// path to visibleName with a "::" separator for large employers (e.g. "HeadHunter::Analytics/Data
// Science"), which would otherwise become a bogus company name and slug. Only the top-level employer
// name is kept; clean names (no "::") pass through untouched.
func hhCompanyName(name string) string {
	name, _, _ = strings.Cut(name, "::")
	return strings.TrimSpace(name)
}

// salaryParagraph renders the structured compensation as a leading paragraph, folded into the
// description because Job has no salary field. Empty when the vacancy states no amount.
func (v hhVacancy) salaryParagraph() string {
	c := v.Compensation
	if c.From == nil && c.To == nil {
		return ""
	}
	var amount string
	switch {
	case c.From != nil && c.To != nil:
		amount = fmt.Sprintf("%d–%d %s", *c.From, *c.To, c.CurrencyCode)
	case c.From != nil:
		amount = fmt.Sprintf("от %d %s", *c.From, c.CurrencyCode)
	default:
		amount = fmt.Sprintf("до %d %s", *c.To, c.CurrencyCode)
	}
	if c.Gross != nil {
		if *c.Gross {
			amount += " (до вычета налогов)"
		} else {
			amount += " (на руки)"
		}
	}
	return sanitizeHTML("<p>Зарплата: " + strings.TrimSpace(amount) + "</p>")
}

// workMode maps hh's structured workFormats enum to our work-mode vocabulary, preferring the most
// remote arrangement a vacancy offers; an unstated/unknown format yields "".
func (v hhVacancy) workMode() string {
	set := map[string]bool{}
	for _, wf := range v.WorkFormats {
		for _, e := range wf.Elements {
			set[strings.ToUpper(strings.TrimSpace(e))] = true
		}
	}
	switch {
	case set["REMOTE"]:
		return "remote"
	case set["HYBRID"]:
		return "hybrid"
	case set["ON_SITE"]:
		return "onsite"
	default:
		return ""
	}
}

// hhEmploymentType maps hh's employment @type enum into vocab.EmploymentTypeValues, leaving
// unmapped types empty so the pipeline's dictionaries decide.
func hhEmploymentType(t string) string {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "FULL":
		return "full_time"
	case "PART":
		return "part_time"
	case "PROJECT":
		return "contract"
	default:
		return ""
	}
}

// detail fetches the vacancy page and returns its sanitized JobPosting description, ok=false on a
// failed request or a page with no JobPosting ld+json (a captcha page among them).
func (s hh) detail(ctx context.Context, vacancyURL string) (string, bool) {
	root, err := s.detailHTTP.GetHTML(ctx, vacancyURL)
	if err != nil {
		return "", false
	}
	var p struct {
		Description string `json:"description"`
	}
	if !LDJobPosting(root, &p) || strings.TrimSpace(p.Description) == "" {
		return "", false
	}
	return sanitizeHTML(p.Description), true
}

// hhStateOf decodes the HH-Lux-InitialState template blob into the slice of state the adapter
// reads. ok=false when the page carries no such template or its JSON does not decode.
func hhStateOf(root *html.Node) (hhState, bool) {
	node := firstByID(root, hhStateID)
	if node == nil {
		return hhState{}, false
	}
	var st hhState
	if err := json.Unmarshal([]byte(textContent(node)), &st); err != nil {
		return hhState{}, false
	}
	return st, true
}
