package sources

import (
	"cmp"
	"context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/time/rate"
)

// jobscz adapts Jobs.cz (jobs.cz), the Czech Republic's largest job board (Alma Career), whose
// postings each name their own employer. Boardless aggregator: one crawl reads the whole
// catalogue (14,971 open postings on 2026-11-22, across every field).
//
// The listing is the site's own server-rendered search, /prace/, 30 cards a page, and it stops
// after page 45: no query reaches past 1,350 rows. So the catalogue is read as one slice per
// field of work (the site's own "obor" filter), and a field holding more than that is split
// again by region (jobscz_list.go). A card names the posting, its employer, its place and its
// pay tags but no body, so this is a HydratingSource that reads the posting's page
// (/rpd/<id>/) only when the catalogue lacks it, up to jobsczDetailBudget a run.
//
// Roughly half the postings are a "partner" page: the employer runs its own career site on the
// site's platform (kaufland.jobs.cz), /rpd/<id>/ redirects there, and that page paints its body
// in the browser from an API robots.txt disallows. Such a posting has no body this adapter may
// read, so it is not stored. An employer with a profile on www.jobs.cz itself is no partner: its
// postings redirect to the profile (/fp/<company>/<id>/), which carries the usual page. See
// providers/jobscz.md.
type jobscz struct {
	http HeaderTextGetter // the pages, with the bucket cookie attached
	// detailBudget bounds one run's detail reads; zero takes jobsczDetailBudget.
	detailBudget int
}

const (
	jobsczBase = "https://www.jobs.cz"

	// jobsczPageSize is the cards a listing page carries; jobsczMaxPages is the deepest page the
	// search serves (any page above it redirects to it), so one query reaches at most
	// jobsczPageSize*jobsczMaxPages rows.
	jobsczPageSize = 30
	jobsczMaxPages = 45
	jobsczReach    = jobsczPageSize * jobsczMaxPages

	// jobsczDetailBudget bounds one run's detail reads. The listing is ~1,060 sequential pages
	// of ~240 KB (~1.3 s each from the crawl host), then at most 800 postings: ~30 minutes in all.
	// The catalogue holds ~15k postings of which about half are partner pages that cost a probe
	// each time, so a cold start reads over ~15 runs; a day's new postings are a few hundred.
	jobsczDetailBudget  = 800
	jobsczDetailWorkers = 2
	jobsczRequestPeriod = 600 * time.Millisecond
	jobsczRequestBurst  = 1
	jobsczPageRetries   = 3
	jobsczRetryBackoff  = 2 * time.Second

	// jobsczPartnerLogo marks a card whose employer runs a partner career site: its logo is served
	// from the platform's recruiting service, and none of the 14 partner cards read on 2026-11-22
	// that carried a logo was a posting with a readable page.
	jobsczPartnerLogo = "my.teamio.com/recruit/logo"
)

// jobsczHeaders pins the request to the site's control bucket. Without the cookie, or with one of
// an earlier test, the edge sends a share of requests to beta.jobs.cz, a different markup this
// adapter does not read. The number is the site's test and it moves (5 in November, 6 in December
// 2026): when pages start to redirect, read it from the Set-Cookie of a plain request.
var jobsczHeaders = map[string]string{"Cookie": "beta_bucket=6%3AB"}

// jobsczFields are the site's "obor" filter values (field[0]=...): 200900001-200900047, minus
// the eight ids that match nothing. A new field is not named here until it is added.
var jobsczFields = []string{
	"200900001", "200900002", "200900003", "200900004", "200900005", "200900007", "200900008",
	"200900009", "200900011", "200900012", "200900013", "200900014", "200900015", "200900017",
	"200900018", "200900019", "200900020", "200900021", "200900022", "200900023", "200900025",
	"200900026", "200900027", "200900029", "200900030", "200900031", "200900032", "200900033",
	"200900034", "200900038", "200900039", "200900040", "200900041", "200900042", "200900043",
	"200900044", "200900045", "200900046", "200900047",
}

// jobsczITFields are the three IT fields, walked first so the detail budget reaches them first.
var jobsczITFields = []string{"200900011", "200900012", "200900013"}

// jobsczRegions are the path slugs of the 13 regions and the foreign slice. Together they cover
// the country; a posting with several places sits in each region it names.
var jobsczRegions = []string{
	"praha", "stredocesky-kraj", "jihocesky-kraj", "plzensky-kraj", "karlovarsky-kraj",
	"ustecky-kraj", "liberecky-kraj", "kralovehradecky-kraj", "pardubicky-kraj", "vysocina-kraj",
	"jihomoravsky-kraj", "olomoucky-kraj", "zlinsky-kraj", "moravskoslezsky-kraj", "zahranici",
}

// NewJobsCz builds the Jobs.cz adapter over g.
func NewJobsCz(g HeaderTextGetter) Source {
	return jobscz{http: g}
}

// pacedJobsCz holds the listing and the page reads of a run to one limiter.
func pacedJobsCz(g HeaderTextGetter) Source {
	return NewJobsCz(jobsczPacer{
		inner:   g,
		limiter: rate.NewLimiter(rate.Every(jobsczRequestPeriod), jobsczRequestBurst),
	})
}

var errJobsCzPartner = errors.New("posting redirects to a Jobs.cz partner")

// jobsCzClient examines redirects before any request is sent to a partner host.
// The adapter paces the retries it owns, and the pinned bucket keeps listings on www.jobs.cz.
func jobsCzClient() *Client {
	c := NewClient()
	c.maxRetries = 0
	c.httpClient.CheckRedirect = jobsCzRedirect
	return c
}

// jobsCzRedirect follows a posting to the same posting on its employer's profile and names the
// redirect to a partner's site. Any other redirect is left unfollowed, so the read fails.
func jobsCzRedirect(req *http.Request, via []*http.Request) error {
	previous := via[len(via)-1].URL
	id := strings.Trim(strings.TrimPrefix(previous.Path, "/rpd/"), "/")
	host := req.URL.Hostname()
	if previous.Hostname() != "www.jobs.cz" || !strings.HasPrefix(previous.Path, "/rpd/") || req.URL.Scheme != "https" {
		return http.ErrUseLastResponse
	}
	switch {
	case host == "www.jobs.cz" && strings.HasPrefix(req.URL.Path, "/fp/") && strings.HasSuffix(req.URL.Path, "/"+id+"/"):
		return nil
	case host != "www.jobs.cz" && strings.HasSuffix(host, ".jobs.cz") && req.URL.Path == "/pd/"+id+"/":
		return errJobsCzPartner
	}
	return http.ErrUseLastResponse
}

type jobsczPacer struct {
	inner   HeaderTextGetter
	limiter waiter
}

func (p jobsczPacer) GetTextWithHeaders(ctx context.Context, url string, headers map[string]string) (string, error) {
	if err := p.limiter.Wait(ctx); err != nil {
		return "", err
	}
	return p.inner.GetTextWithHeaders(ctx, url, headers)
}

func (jobscz) Provider() string { return "jobscz" }

// boardless: one crawl covers the whole catalogue, there is no per-tenant board id.
func (jobscz) Boardless() {}

// Every posting names its own employer, so Jobs.cz stays in the source facet and in the
// cross-source duplicate suppression set.
func (jobscz) Aggregator() {}

// FullCatalog: list reads the whole catalogue or fails, so what a finished crawl did not see may be
// closed whoever the employer. Closed by employer alone, a company that took down its last posting
// was in no later run, and the posting stayed open for good (2,017 on 2026-12-27).
func (jobscz) FullCatalog() {}

func (s jobscz) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists the catalogue, refreshes the postings already stored and reads the page of up to
// the budget of the rest: half of it goes to the newest, the other half to a window that moves
// through the remainder, because a partner page is never stored and comes back unseen every run.
// What is left unread keeps its identity as a Deferred marker: an open posting stays open, and a
// closed one is not reopened with a text nobody read.
func (s jobscz) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	items, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	var own []jobsczItem
	var partner []Job
	for _, it := range items {
		if it.Partner {
			partner = append(partner, deferredDetail(it.ID, jobsczPostingURL(it.ID), it.Company))
			continue
		}
		own = append(own, it)
	}
	budget := cmp.Or(s.detailBudget, jobsczDetailBudget)
	// Ids are fixed-width and rise with time, so their text order is the order of publication.
	newestFirst := func(items []jobsczItem) {
		slices.SortFunc(items, func(a, b jobsczItem) int { return strings.Compare(b.ID, a.ID) })
	}
	jobs, err := hydrateNew(ctx, hydration{Provider: "jobscz", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: budget, Backlog: budget / 2, Workers: jobsczDetailWorkers, DeferIdentities: true},
		own, seen, DetailGate{}, newestFirst,
		func(it jobsczItem) Job {
			return Job{ExternalID: it.ID, URL: jobsczPostingURL(it.ID), Title: it.Title, Company: it.Company}
		},
		func(it jobsczItem) any { return it.ID },
		s.detail)
	if err != nil {
		return nil, err
	}
	return append(jobs, partner...), nil
}

// detail reads one posting page. ok=false with a nil error is a posting the site no longer has. One
// that moved to a partner's site keeps its identity: a row stored before the move stays open for as
// long as the listing names it. An error leaves the posting for a later run.
func (s jobscz) detail(ctx context.Context, it jobsczItem) (Job, bool, error) {
	page, err := s.get(ctx, jobsczPostingURL(it.ID))
	if errors.Is(err, errJobsCzPartner) {
		return deferredDetail(it.ID, jobsczPostingURL(it.ID), it.Company), true, nil
	}
	if isGone(err) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	if d, ok := jobsczParseDetail(page); ok {
		if job, ok := d.toJob(it); ok {
			return job, true, nil
		}
	}
	return Job{}, false, errNoPosting
}

// get asks for a page, asking again when the edge answers a failure.
func (s jobscz) get(ctx context.Context, u string) (string, error) {
	var page string
	err := retryWhile(ctx, jobsczPageRetries, jobsczRetryBackoff, isRefused, func() error {
		var err error
		page, err = s.http.GetTextWithHeaders(ctx, u, jobsczHeaders)
		return err
	})
	return page, err
}

// jobsczItem is one listing card, reduced to what the adapter reads.
type jobsczItem struct {
	ID       string
	Title    string
	Company  string
	Location string
	// Tags are the card's neutral tags: "Možnost občasné práce z domova" and the like.
	Tags []string
	// Partner is a card whose posting lives on an employer's partner career site.
	Partner bool
}

// jobsczQuery builds a listing URL: the region path when region is set, a field filter when
// field is set, and the page.
func jobsczQuery(region, field string, page int) string {
	u := jobsczBase + "/prace/"
	q := url.Values{}
	if region != "" {
		u += region + "/"
	}
	if region != "" && region != "zahranici" {
		// Keep domestic results in their region. The foreign slice rejects a radius.
		q.Set("locality[radius]", "0")
	}
	if field != "" {
		q.Set("field[0]", field)
	}
	q.Set("page", strconv.Itoa(page))
	return u + "?" + jobsczEncode(q)
}

// jobsczEncode is url.Values.Encode with the brackets left bare, the form the site's own links
// use.
func jobsczEncode(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+url.QueryEscape(q.Get(k)))
	}
	return strings.Join(parts, "&")
}

var (
	jobsczTotalRe    = regexp.MustCompile(`Našli jsme <strong>([^<]*)</strong>`)
	jobsczIDRe       = regexp.MustCompile(`data-jobad-id="(\d+)"`)
	jobsczTitleRe    = regexp.MustCompile(`data-test-ad-title="([^"]*)"`)
	jobsczCompanyRe  = regexp.MustCompile(`SearchResultCard__footerItem"\s*>\s*<span translate="no">(.*?)</span>`)
	jobsczLocalityRe = regexp.MustCompile(`(?s)data-test="serp-locality"[^>]*>\s*(.*?)\s*</li>`)
	jobsczTagRe      = regexp.MustCompile(`(?s)Tag--neutral[^>]*>\s*(.*?)\s*</span>`)
)

// jobsczTotal reads how many postings a listing page states: "Našli jsme 14 971 nabídek", or in
// words for a single one and for none. ok is false for a page that states nothing: the search form
// an unknown filter gets, or a changed markup.
func jobsczTotal(page string) (int, bool) {
	m := jobsczTotalRe.FindStringSubmatch(page)
	if m == nil {
		if strings.Contains(page, "Našli jsme pouze <strong>jednu</strong>") {
			return 1, true
		}
		return 0, strings.Contains(page, "Nenašli jsme <strong>")
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, m[1])
	n, err := strconv.Atoi(digits)
	return n, err == nil
}

// jobsczCards reads the cards of a listing page.
func jobsczCards(page string) []jobsczItem {
	var out []jobsczItem
	for _, card := range strings.Split(page, "<article")[1:] {
		card, _, _ = strings.Cut(card, "</article>")
		id := jobsczIDRe.FindStringSubmatch(card)
		if id == nil {
			continue
		}
		it := jobsczItem{
			ID:      id[1],
			Partner: strings.Contains(card, jobsczPartnerLogo),
		}
		if m := jobsczTitleRe.FindStringSubmatch(card); m != nil {
			it.Title = jobsczText(m[1])
		}
		if m := jobsczCompanyRe.FindStringSubmatch(card); m != nil {
			it.Company = jobsczText(m[1])
		}
		if m := jobsczLocalityRe.FindStringSubmatch(card); m != nil {
			it.Location = jobsczText(m[1])
		}
		for _, m := range jobsczTagRe.FindAllStringSubmatch(card, -1) {
			it.Tags = append(it.Tags, jobsczText(m[1]))
		}
		out = append(out, it)
	}
	return out
}

// jobsczText is a card's or page's inline text: tags dropped, entities decoded, whitespace
// collapsed.
func jobsczText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(jobsczTagStripRe.ReplaceAllString(s, " "))), " ")
}

var jobsczTagStripRe = regexp.MustCompile(`<[^>]*>`)

func jobsczPostingURL(id string) string {
	return jobsczBase + "/rpd/" + url.PathEscape(id) + "/"
}
