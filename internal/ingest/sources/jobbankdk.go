package sources

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// jobbankdk adapts Akademikernes Jobbank (jobbank.dk, formerly akademikernesjobbank.dk), the
// Danish job board for graduates and academics. It is boardless and an aggregator; the employer
// is read per posting. See providers/jobbankdk.md for what was verified live.
//
// The posting set is the jobs sitemap, which carries only each posting's URL, so every fact is
// bought with the posting page's schema.org JobPosting. Cloudflare answers a plain client with a
// challenge on every path, sitemap included; the impersonating fetcher of the Scrapling tier is
// served (see scraplingProviders). The adapter hydrates only postings the catalogue lacks, newest
// id first, and refreshes the rest by identity.
type jobbankdk struct {
	sitemap        XMLGetter
	pages          HTMLGetter
	limiter        waiter
	maxNewPerRun   int
	deadlineMargin time.Duration
	now            func() time.Time
}

const (
	jobbankdkHost       = "jobbank.dk"
	jobbankdkBaseURL    = "https://" + jobbankdkHost
	jobbankdkSitemapURL = jobbankdkBaseURL + "/sitemap/xml/jobs/"

	// jobbankdkRequestInterval paces posting pages at two a second over two workers: robots.txt
	// asks for a Host-load of 2, and a page answered in ~0.5s through the tier (2026-12-04).
	jobbankdkRequestInterval = 500 * time.Millisecond
	jobbankdkDetailWorkers   = 2
	// jobbankdkMaxNewPerRun bounds how many unseen postings one run reads: 1,200 pages at two a
	// second is ten minutes. The catalogue is ~11k postings, so the first runs take it in slices.
	// A quarter of the budget is a moving backlog window: a posting the pipeline discards unsaved
	// stays unseen, so newest-first alone would stall behind those.
	jobbankdkMaxNewPerRun   = 1200
	jobbankdkDeadlineMargin = 5 * time.Minute
)

// NewJobbankDK builds the adapter: the sitemap is read over sitemap, the posting pages over pages.
func NewJobbankDK(sitemap XMLGetter, pages HTMLGetter) Source {
	return jobbankdk{
		sitemap:        sitemap,
		pages:          pages,
		limiter:        rate.NewLimiter(rate.Every(jobbankdkRequestInterval), 1),
		maxNewPerRun:   jobbankdkMaxNewPerRun,
		deadlineMargin: jobbankdkDeadlineMargin,
		now:            time.Now,
	}
}

func (jobbankdk) Provider() string { return "jobbankdk" }

// One national board, no per-tenant id.
func (jobbankdk) Boardless() {}

// Thousands of employers post here, each named per posting.
func (jobbankdk) Aggregator() {}

// jobbankdkPosting is one sitemap entry: the posting id and its canonical URL.
type jobbankdkPosting struct {
	id  int64
	url string
}

func (p jobbankdkPosting) externalID() string { return strconv.FormatInt(p.id, 10) }

// jobbankdkPostingPath matches a posting URL, /job/<id>/. The listing pages add cosmetic employer
// and title slugs after the id; the sitemap does not, and the id alone is the identity.
var jobbankdkPostingPath = regexp.MustCompile(`^/job/(\d+)/?$`)

func jobbankdkParsePosting(raw string) (jobbankdkPosting, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != jobbankdkHost {
		return jobbankdkPosting{}, false
	}
	m := jobbankdkPostingPath.FindStringSubmatch(u.Path)
	if m == nil {
		return jobbankdkPosting{}, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || id <= 0 {
		return jobbankdkPosting{}, false
	}
	return jobbankdkPosting{id: id, url: fmt.Sprintf("%s/job/%d/", jobbankdkBaseURL, id)}, true
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s jobbankdk) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s jobbankdk) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	return s.FetchNewGated(ctx, e, seen, DetailGate{})
}

// FetchNewGated lists the sitemap, refreshes the postings already stored, and reads up to
// maxNewPerRun of the rest: the newest three quarters and a moving backlog window for the last
// quarter (hydrationLanes). The coverage gate cannot be asked before the page,
// since the sitemap names no employer. A posting whose page cannot be read is not yielded; a
// later run tries again.
func (s jobbankdk) FetchNewGated(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool, _ DetailGate) ([]Job, error) {
	postings, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{Provider: "jobbankdk", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Workers: jobbankdkDetailWorkers, Deadline: s.deadlineMargin}, postings, seen, DetailGate{},
		s.order,
		func(p jobbankdkPosting) Job { return Job{ExternalID: p.externalID(), URL: p.url} },
		func(p jobbankdkPosting) any { return p.id },
		s.detail)
}

// order moves the postings this run buys to the head of the unseen slice, newest first then
// the backlog window; hydrateNew reads the head up to maxNewPerRun.
func (s jobbankdk) order(unseen []jobbankdkPosting) {
	backlog := s.maxNewPerRun / 4
	copy(unseen, hydrationLanes(unseen, s.maxNewPerRun-backlog, backlog, s.now()))
}

// list reads the jobs sitemap, newest id first. It failing fails the crawl.
func (s jobbankdk) list(ctx context.Context) ([]jobbankdkPosting, error) {
	doc, err := getSitemap(ctx, s.sitemap, jobbankdkSitemapURL)
	if err != nil {
		return nil, fmt.Errorf("jobbankdk: sitemap: %w", err)
	}
	ids := make(map[int64]bool)
	var out []jobbankdkPosting
	for _, u := range doc.URLs {
		p, ok := jobbankdkParsePosting(strings.TrimSpace(u.Loc))
		if !ok || ids[p.id] {
			continue
		}
		ids[p.id] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("jobbankdk: sitemap lists no posting")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id > out[j].id })
	return out, nil
}

// jobbankdkLD is the part of the posting page's schema.org JobPosting the adapter reads.
type jobbankdkLD struct {
	Title              string          `json:"title"`
	Description        string          `json:"description"`
	DatePosted         string          `json:"datePosted"`
	EmploymentType     json.RawMessage `json:"employmentType"`
	JobLocation        json.RawMessage `json:"jobLocation"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
}

type jobbankdkPlace struct {
	Address struct {
		Locality string `json:"addressLocality"`
		Country  string `json:"addressCountry"`
	} `json:"address"`
}

// detail reads one posting page. ok=false with a nil error is the site's answer that the posting
// is gone (it answers 410); an error is the absence of an answer.
func (s jobbankdk) detail(ctx context.Context, p jobbankdkPosting) (Job, bool, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return Job{}, false, err
	}
	root, err := s.pages.GetHTML(ctx, p.url)
	if err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		return Job{}, false, err
	}
	var ld jobbankdkLD
	if !ldJobPosting(root, &ld) {
		// Not a gone answer: a Cloudflare challenge page answers the same way.
		return Job{}, false, errNoPosting
	}
	job, ok := jobbankdkJob(ld, p)
	return job, ok, nil
}

// jobbankdkJob maps a posting's JobPosting to a Job. ok is false for one with no title, employer
// or body.
func jobbankdkJob(ld jobbankdkLD, p jobbankdkPosting) (Job, bool) {
	title := strings.Join(strings.Fields(ld.Title), " ")
	company := strings.TrimSpace(ld.HiringOrganization.Name)
	body := sanitizeHTML(ld.Description)
	if title == "" || company == "" || strings.TrimSpace(body) == "" {
		return Job{}, false
	}
	j := Job{
		ExternalID:  p.externalID(),
		URL:         p.url,
		Title:       title,
		Company:     company,
		Description: body,
		PostedAt:    parseDate(strings.TrimSpace(ld.DatePosted)),
	}
	var places []string
	for _, pl := range turijobsOneOrMany[jobbankdkPlace](ld.JobLocation) {
		if city := strings.TrimSpace(pl.Address.Locality); city != "" && !slices.Contains(places, city) {
			places = append(places, city)
		}
		if code := location.NormalizeCountry(strings.TrimSpace(pl.Address.Country)); code != "" && !slices.Contains(j.Countries, code) {
			j.Countries = append(j.Countries, code)
		}
	}
	j.Location = strings.Join(places, "; ")
	for _, t := range turijobsOneOrMany[string](ld.EmploymentType) {
		switch strings.ToUpper(strings.TrimSpace(t)) {
		case "FULL_TIME":
			j.EmploymentType = "full_time"
		case "PART_TIME":
			j.EmploymentType = "part_time"
		case "INTERN", "INTERNSHIP":
			j.EmploymentType = "internship"
		}
		if j.EmploymentType != "" {
			break
		}
	}
	return j, true
}
