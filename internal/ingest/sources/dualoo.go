package sources

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"log"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/time/rate"
)

// dualoo adapts Dualoo (jobs.dualoo.com), a Swiss ATS for SMEs, municipalities and care homes,
// most of them in German-speaking Switzerland. Every customer's postings live on the one host,
// either under its careers portal (/portal/<code>/<uuid>/detail) or as a bare link
// (/link/<uuid>/detail), and robots.txt advertises a sitemap index with one sitemap per customer
// (hundreds of customers, thousands of postings). The adapter is boardless: the posting set is that index,
// and the employer is read per posting.
//
// robots.txt disallows every apply form and a list of portals; the sitemap index names
// none of those portals, so walking it reads only what robots allows.
//
// The sitemaps carry each posting's URL and lastmod, so every fact is bought with the posting
// page: its schema.org JobPosting, or the few facts beside an ad that is a picture
// (dualooPictureJob). The adapter hydrates only postings the catalogue lacks, newest
// first plus a moving backlog window (hydrationLanes), and refreshes the rest by identity.
//
// It is marked an aggregator because it serves many employers under one provider, which keeps it
// in the source facet. It does NOT claim fullCatalog: nothing states how many postings the
// sitemaps should hold.
type dualoo struct {
	sitemap        XMLGetter
	pages          HTMLGetter
	limiter        waiter
	fresh, backlog int
	deadlineMargin time.Duration
	now            func() time.Time
}

const (
	dualooHost         = "jobs.dualoo.com"
	dualooSitemapIndex = "https://" + dualooHost + "/sitemap_index.xml"

	// dualooRequestInterval paces every request — the customer sitemaps and the posting
	// pages alike — at one a second.
	dualooRequestInterval = time.Second
	dualooDetailWorkers   = 2
	// dualooFreshPerRun and dualooBacklogPerRun bound one run's page reads to twenty minutes,
	// which with the listing fits the default 50-minute run; the initial backlog drains over
	// several runs.
	dualooFreshPerRun    = 900
	dualooBacklogPerRun  = 300
	dualooDeadlineMargin = 5 * time.Minute
)

// NewDualoo builds the adapter: the sitemaps are read over sitemap, the posting pages over pages.
func NewDualoo(sitemap XMLGetter, pages HTMLGetter) Source {
	return dualoo{
		sitemap:        sitemap,
		pages:          pages,
		limiter:        rate.NewLimiter(rate.Every(dualooRequestInterval), 1),
		fresh:          dualooFreshPerRun,
		backlog:        dualooBacklogPerRun,
		deadlineMargin: dualooDeadlineMargin,
		now:            time.Now,
	}
}

func (dualoo) Provider() string { return "dualoo" }

// The sitemap index is the whole crawl; no per-customer board is needed to reach a posting.
func (dualoo) Boardless() {}

// Many employers publish through it, each named per posting.
func (dualoo) Aggregator() {}

// dualooPostingPath matches a posting's path in either of its two forms and captures its UUID.
var dualooPostingPath = regexp.MustCompile(`^/(?:portal/[a-z0-9-]+|link)/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/detail$`)

// dualooTestSitemap matches the customer sitemaps of the vendor's own test tenants, which publish
// to the live index: "michele-testing-ag" (duplicates postings),
// "test-language-prod", smoke tests named by date ("smoketest-9-3-226-dualoo-ag"), and the demo
// tenants "vorlagen-ag" and "deg", whose sample ads name Vorlagen AG, Muster AG or Dualoo AG.
// Dualoo AG's own sitemap ("dualoo-ag") is a real employer and is kept, and
// "test" must be a whole slug word, so an employer such as Testo is not mistaken for one.
var dualooTestSitemap = regexp.MustCompile(`^/sitemap_(?:(?:.*-)?(?:smoketest|testing|test)(?:-.*)?|[0-9-]+-dualoo-ag|vorlagen-ag|deg)\.xml$`)

// dualooPosting is one sitemap entry.
type dualooPosting struct {
	id      string
	url     string
	lastmod string
	portal  bool
}

func dualooParsePosting(raw, lastmod string) (dualooPosting, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host != dualooHost {
		return dualooPosting{}, false
	}
	m := dualooPostingPath.FindStringSubmatch(u.Path)
	if m == nil {
		return dualooPosting{}, false
	}
	return dualooPosting{
		id:      m[1],
		url:     u.String(),
		lastmod: strings.TrimSpace(lastmod),
		portal:  strings.HasPrefix(u.Path, "/portal/"),
	}, true
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s dualoo) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists the sitemaps, refreshes the postings already stored, and reads a bounded slice
// of the rest. A posting whose page cannot be read is not yielded; a later run tries again.
func (s dualoo) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	postings, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{Provider: "dualoo", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.fresh + s.backlog, Backlog: s.backlog, Now: s.now(),
		Workers: dualooDetailWorkers, Deadline: s.deadlineMargin}, postings, seen, DetailGate{}, nil,
		func(p dualooPosting) Job { return Job{ExternalID: p.id, URL: p.url} },
		func(p dualooPosting) any { return p.id },
		s.detail)
}

// list walks the sitemap index and every customer sitemap it names, newest lastmod first. The
// index failing fails the crawl. A customer sitemap failing is skipped — that customer's
// postings simply go unlisted this run, which the company-scoped sweep does not read as a
// closure — unless every one of them failed, which is no listing at all.
func (s dualoo) list(ctx context.Context) ([]dualooPosting, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	index, err := getSitemap(ctx, s.sitemap, dualooSitemapIndex)
	if err != nil {
		return nil, fmt.Errorf("dualoo: sitemap index: %w", err)
	}
	byID := map[string]int{}
	var out []dualooPosting
	var read, failed int
	for _, sm := range index.Sitemaps {
		loc := resolveSitemapLoc(dualooSitemapIndex, sm.Loc)
		if u, err := url.Parse(loc); err != nil || u.Host != dualooHost || dualooTestSitemap.MatchString(u.Path) {
			continue
		}
		if err := s.limiter.Wait(ctx); err != nil {
			return nil, err
		}
		doc, err := getSitemap(ctx, s.sitemap, loc)
		if err != nil {
			failed++
			log.Printf("dualoo: sitemap %s: %v", loc, err)
			continue
		}
		read++
		for _, u := range doc.URLs {
			p, ok := dualooParsePosting(u.Loc, u.LastMod)
			if !ok {
				continue
			}
			// One posting can be listed both under its portal and as a bare link; the
			// portal URL is the one its employer's careers page links to.
			if i, dup := byID[p.id]; dup {
				if p.portal && !out[i].portal {
					out[i] = p
				}
				continue
			}
			byID[p.id] = len(out)
			out = append(out, p)
		}
	}
	if read == 0 {
		return nil, fmt.Errorf("dualoo: none of %d customer sitemaps could be read", failed)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("dualoo: sitemaps list no posting")
	}
	// lastmod is an ISO date, so the string order is the date order.
	slices.SortStableFunc(out, func(a, b dualooPosting) int { return cmp.Compare(b.lastmod, a.lastmod) })
	return out, nil
}

// dualooLD is the part of the posting page's schema.org JobPosting the adapter reads. Each body
// block carries its own heading ("Ihre Aufgaben", "Ihr Profil", "Wir bieten").
type dualooLD struct {
	Title              string          `json:"title"`
	Description        string          `json:"description"`
	Responsibilities   string          `json:"responsibilities"`
	Skills             string          `json:"skills"`
	Qualifications     string          `json:"qualifications"`
	JobBenefits        string          `json:"jobBenefits"`
	DatePosted         string          `json:"datePosted"`
	EmploymentType     json.RawMessage `json:"employmentType"`
	JobLocationType    string          `json:"jobLocationType"`
	JobLocation        schemaPlaces    `json:"jobLocation"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
}

// detail reads one posting page. ok=false with a nil error is the site's answer that the posting
// is gone (404/410); an error is the absence of an answer.
func (s dualoo) detail(ctx context.Context, p dualooPosting) (Job, bool, error) {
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
	var ld dualooLD
	if ldJobPosting(root, &ld) {
		job, ok := dualooJob(ld, p)
		return job, ok, nil
	}
	if firstByClass(root, "advertisementPdf") != nil {
		if job, ok := dualooPictureJob(metaProperty(root, "og:title"), metaProperty(root, "og:description"), p); ok {
			return job, true, nil
		}
	}
	// Not a gone answer: the site answers a removed posting with a 404.
	return Job{}, false, errNoPosting
}

// dualooJob maps a posting's JobPosting to a Job. ok is false for one with no title, employer or
// body.
func dualooJob(ld dualooLD, p dualooPosting) (Job, bool) {
	title := strings.Join(strings.Fields(html.UnescapeString(ld.Title)), " ")
	company := strings.TrimSpace(html.UnescapeString(ld.HiringOrganization.Name))
	body := sanitizeHTML(ld.Description + ld.Responsibilities + ld.Skills + ld.Qualifications + ld.JobBenefits)
	if title == "" || company == "" || strings.TrimSpace(body) == "" {
		return Job{}, false
	}
	j := Job{
		ExternalID:     p.id,
		URL:            p.url,
		Title:          title,
		Company:        company,
		Description:    body,
		PostedAt:       parseRFC3339OrDate(strings.TrimSpace(ld.DatePosted)),
		EmploymentType: schemaFixedTermEmploymentType(ld.EmploymentType),
	}
	j.Location, j.Countries = schemaPlacesLocation(ld.JobLocation)
	if IsTelecommute(ld.JobLocationType) {
		j.WorkMode, j.Remote = "remote", true
	}
	return j, true
}

// dualooPlace splits a picture posting's place ("6018 Buttisholz") into postal code and town.
var dualooPlace = regexp.MustCompile(`^(\d{4,5}) (.+)$`)

// dualooPictureJob maps a posting whose ad is an uploaded document: its page shows a picture of
// it and carries no JobPosting. The only text is what the page states for link previews, four
// facts labelled in the posting's language and always in this order: "Firma: Huber Kontech AG |
// Stellenantritt: ab sofort | Standort: 6018 Buttisholz | Arbeitsverhältnis: unbefristet". ok is
// false for a page that states anything else.
func dualooPictureJob(title, preview string, p dualooPosting) (Job, bool) {
	title = collapseSpace(title)
	facts := strings.Split(collapseSpace(preview), " | ")
	if title == "" || len(facts) != 4 {
		return Job{}, false
	}
	_, company, _ := strings.Cut(facts[0], ": ")
	if company == "" {
		return Job{}, false
	}
	var body strings.Builder
	for _, fact := range facts[1:] {
		body.WriteString("<li>" + html.EscapeString(fact) + "</li>")
	}
	j := Job{
		ExternalID:  p.id,
		URL:         p.url,
		Title:       title,
		Company:     company,
		Description: "<ul>" + body.String() + "</ul>",
		// The page states no date, and the sitemap's last change is never before the posting.
		PostedAt: parseDate(p.lastmod),
	}
	_, j.Location, _ = strings.Cut(facts[2], ": ")
	if m := dualooPlace.FindStringSubmatch(j.Location); m != nil {
		j.Location = m[2]
		j.FallbackCountries = dualooPostcodeCountry(m[1], company)
	}
	return j, true
}

// dualooPostcodeCountry reads the country of a picture posting off its postal code, for a town
// the location dictionary does not place by itself. Four digits are Swiss on this Swiss platform,
// except Liechtenstein's range and an employer that names itself Austrian, whose codes look the
// same.
func dualooPostcodeCountry(code, company string) []string {
	switch {
	case len(code) != 4:
		return nil
	case code >= "9485" && code <= "9498":
		return []string{"li"}
	case strings.Contains(company, "Österreich"):
		return []string{"at"}
	}
	return []string{"ch"}
}
