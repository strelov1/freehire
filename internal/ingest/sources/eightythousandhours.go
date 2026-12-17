package sources

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// eightythousandhours adapts the 80,000 Hours Job Board (jobs.80000hours.org), a curated list of
// about a thousand roles at impact organisations (AI safety, biosecurity, policy, nonprofits). It
// is boardless and an aggregator: the employer is read per posting. See
// providers/eightythousandhours.md for what was measured.
//
// The board is a Nuxt page over a public Algolia index. The search-only credentials ship in the
// page's own script and are read fresh each run, because they are the site's to rotate; the ones
// measured are the fallback. A hit carries the title, employer, places, role type, the dates and
// the employer's own apply link (an ATS for about a third, an organisation page, Google Doc or
// Notion page for the rest), plus a short HTML summary of the role. The full text is not in the
// index, so the summary is the body.
type eightythousandhours struct {
	http eightyHTTP
	// hitsCap is how many hits one query can page through (the index's paginationLimitedTo).
	hitsCap int
	now     func() time.Time
}

type eightyHTTP interface {
	TextGetter
	HeaderJSONPoster
}

const (
	eightyHomeURL = "https://jobs.80000hours.org/"
	// eightyJobURL is the board's own link to one posting: the page opens the card for jobPk.
	eightyJobURL = eightyHomeURL + "?jobPk=%s"
	// Measured 2026-12-17; the page's own values replace them when it states them. The search key
	// is not kept here: it is read from the page on every run, and a page that states none fails
	// the crawl.
	eightyFallbackApp   = "W6KM1UDIB3"
	eightyFallbackIndex = "jobs_prod"
	// eightyPageSize is the largest page the index serves; paginationLimitedTo is 1,000 hits, so
	// a query reads at most ten pages.
	eightyPageSize = 100
	eightyHitsCap  = 1000
	// eightySliceFacet partitions the index when it outgrows one query: a posting has at least
	// one role type, and the walk checks that the slices cover the whole index.
	eightySliceFacet = "tags_role_type"
	// eightyMaxQueries bounds one run; ten pages for each of the few role types is far below it.
	eightyMaxQueries = 200
)

var (
	eightyAppIDRE = regexp.MustCompile(`^[A-Za-z0-9]{6,16}$`)
	eightyKeyRE   = regexp.MustCompile(`^[A-Za-z0-9]{8,64}$`)
	eightyIndexRE = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	// The page states its config as a JS object (`algoliaApiKey:"..."`) and may also carry it as
	// escaped JSON (`\"algoliaApiKey\":\"...\"`).
	eightyAppIDField = regexp.MustCompile(`algoliaApplicationId\\?"?\s*:\s*\\?"([A-Za-z0-9]+)`)
	eightyKeyField   = regexp.MustCompile(`algoliaApiKey\\?"?\s*:\s*\\?"([A-Za-z0-9]+)`)
	eightyIndexField = regexp.MustCompile(`algoliaJobsIndex\\?"?\s*:\s*\\?"([a-z0-9_]+)`)
)

// NewEightyThousandHours builds the adapter over the given client.
func NewEightyThousandHours(c eightyHTTP) Source {
	return eightythousandhours{http: c, hitsCap: eightyHitsCap, now: time.Now}
}

func (eightythousandhours) Provider() string { return "eightythousandhours" }

// One global board, no per-tenant id.
func (eightythousandhours) Boardless() {}

// Organisations post here, each named per posting.
func (eightythousandhours) Aggregator() {}

// fullCatalog: one run reads the whole index and proves it against the index's own count
// (list), a query that fails fails the run, and a posting the index drops is gone from the board.
func (eightythousandhours) FullCatalog() {}

type eightyCreds struct{ app, key, index string }

func (c eightyCreds) queryURL() string {
	return fmt.Sprintf("https://%s-dsn.algolia.net/1/indexes/%s/query", c.app, c.index)
}

func (c eightyCreds) headers() map[string]string {
	return map[string]string{"X-Algolia-Application-Id": c.app, "X-Algolia-API-Key": c.key}
}

// creds reads the search credentials from the board's home page. The application id and index
// fall back to the measured values if the page states none; the key has no fallback, so a page
// that moved its config fails the crawl with a clear error instead of a refused query.
func (s eightythousandhours) creds(ctx context.Context) (eightyCreds, error) {
	c := eightyCreds{app: eightyFallbackApp, index: eightyFallbackIndex}
	page, err := s.http.GetText(ctx, eightyHomeURL)
	if err != nil {
		return c, fmt.Errorf("eightythousandhours: home page: %w", err)
	}
	if m := eightyAppIDField.FindStringSubmatch(page); m != nil && eightyAppIDRE.MatchString(m[1]) {
		c.app = m[1]
	}
	if m := eightyKeyField.FindStringSubmatch(page); m != nil && eightyKeyRE.MatchString(m[1]) {
		c.key = m[1]
	}
	if m := eightyIndexField.FindStringSubmatch(page); m != nil && eightyIndexRE.MatchString(m[1]) {
		c.index = m[1]
	}
	if c.key == "" {
		return c, fmt.Errorf("eightythousandhours: the home page states no Algolia search key")
	}
	return c, nil
}

// eightyHit is the part of an index record the adapter reads.
type eightyHit struct {
	ObjectID         string   `json:"objectID"`
	Title            string   `json:"title"`
	CompanyName      string   `json:"company_name"`
	URLExternal      string   `json:"url_external"`
	DescriptionShort string   `json:"description_short"`
	PostedAt         int64    `json:"posted_at"`
	CreatedAt        int64    `json:"created_at"`
	ClosesAt         *int64   `json:"closes_at"`
	Evergreen        bool     `json:"evergreen"`
	CardLocations    []string `json:"card_locations"`
	TagsCountry      []string `json:"tags_country"`
	TagsRoleType     []string `json:"tags_role_type"`
	TagsLocationType []string `json:"tags_location_type"`
}

var eightyAttributes = []string{
	"objectID", "title", "company_name", "url_external", "description_short", "posted_at", "created_at",
	"closes_at", "evergreen", "card_locations", "tags_country", "tags_role_type", "tags_location_type",
}

type eightyResult struct {
	Hits    []eightyHit                  `json:"hits"`
	NbHits  int                          `json:"nbHits"`
	NbPages int                          `json:"nbPages"`
	Facets  map[string]map[string]uint32 `json:"facets"`
}

type eightyWalk struct {
	s      eightythousandhours
	creds  eightyCreds
	budget int
}

func (w *eightyWalk) query(ctx context.Context, page int, facetFilter string, withFacets bool) (eightyResult, error) {
	if w.budget <= 0 {
		return eightyResult{}, fmt.Errorf("eightythousandhours: query budget of %d exhausted before the walk ended", eightyMaxQueries)
	}
	w.budget--
	body := map[string]any{
		"query":                 "",
		"hitsPerPage":           eightyPageSize,
		"page":                  page,
		"attributesToRetrieve":  eightyAttributes,
		"attributesToHighlight": []string{},
		"attributesToSnippet":   []string{},
		"analytics":             false,
	}
	if withFacets {
		body["facets"] = []string{eightySliceFacet}
	}
	if facetFilter != "" {
		body["facetFilters"] = [][]string{{facetFilter}}
	}
	var r eightyResult
	if err := w.s.http.PostJSONWithHeaders(ctx, w.creds.queryURL(), w.creds.headers(), body, &r); err != nil {
		return eightyResult{}, fmt.Errorf("eightythousandhours: query: %w", err)
	}
	return r, nil
}

// pages reads one query to its end: first holds page 0, and every later page up to nbPages is
// read. A query the index cannot page through whole (more than eightyHitsCap hits) is an error.
func (w *eightyWalk) pages(ctx context.Context, first eightyResult, facetFilter string, add func([]eightyHit)) error {
	if first.NbHits > w.s.hitsCap {
		return fmt.Errorf("eightythousandhours: %d hits exceed the %d one query can page through", first.NbHits, w.s.hitsCap)
	}
	add(first.Hits)
	for page := 1; page < first.NbPages; page++ {
		r, err := w.query(ctx, page, facetFilter, false)
		if err != nil {
			return err
		}
		if len(r.Hits) == 0 {
			return fmt.Errorf("eightythousandhours: page %d of %d came back empty", page, first.NbPages)
		}
		add(r.Hits)
	}
	return nil
}

// list returns every record. The unfiltered query is read whole when the index fits one query;
// otherwise it is partitioned by role type. Either way the distinct records read must reach the
// index's own count for the whole board, or the crawl fails instead of reporting a part as all.
func (s eightythousandhours) list(ctx context.Context) ([]eightyHit, error) {
	creds, err := s.creds(ctx)
	if err != nil {
		return nil, err
	}
	w := &eightyWalk{s: s, creds: creds, budget: eightyMaxQueries}
	first, err := w.query(ctx, 0, "", true)
	if err != nil {
		return nil, err
	}
	if first.NbHits == 0 {
		return nil, fmt.Errorf("eightythousandhours: the index reports no postings")
	}
	seen := map[string]bool{}
	var out []eightyHit
	add := func(hits []eightyHit) {
		for _, h := range hits {
			if h.ObjectID != "" && !seen[h.ObjectID] {
				seen[h.ObjectID] = true
				out = append(out, h)
			}
		}
	}
	if first.NbHits <= s.hitsCap {
		if err := w.pages(ctx, first, "", add); err != nil {
			return nil, err
		}
	} else {
		types := first.Facets[eightySliceFacet]
		if len(types) == 0 {
			return nil, fmt.Errorf("eightythousandhours: %d hits and no %s facet to partition them by", first.NbHits, eightySliceFacet)
		}
		for value := range types {
			filter := eightySliceFacet + ":" + value
			r, err := w.query(ctx, 0, filter, false)
			if err != nil {
				return nil, err
			}
			if err := w.pages(ctx, r, filter, add); err != nil {
				return nil, err
			}
		}
	}
	if len(out) < first.NbHits {
		return nil, fmt.Errorf("eightythousandhours: read %d of the index's %d postings", len(out), first.NbHits)
	}
	// A record can change role type, or a new one arrive, while the partitions are read, which would
	// let a gap in one partition be filled by a stranger in another: the index must still count what
	// it counted when the walk began, or the run is not proven complete.
	after, err := w.query(ctx, 0, "", false)
	if err != nil {
		return nil, err
	}
	if after.NbHits != first.NbHits {
		return nil, fmt.Errorf("eightythousandhours: the index changed from %d to %d postings during the walk", first.NbHits, after.NbHits)
	}
	return out, nil
}

// Fetch lists the whole index; the hit carries the body, so there is no detail request.
func (s eightythousandhours) Fetch(ctx context.Context, _ CompanyEntry) ([]Job, error) {
	hits, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var jobs []Job
	for _, h := range hits {
		if job, ok := h.toJob(now); ok {
			jobs = append(jobs, job)
		} else if h.unreadable(now) {
			// The index lists it but a field is missing: not a removal, so the sweep must not close it.
			jobs = append(jobs, unreadableDetail(h.ObjectID, fmt.Sprintf(eightyJobURL, url.QueryEscape(h.ObjectID)), strings.TrimSpace(h.CompanyName)))
		}
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("eightythousandhours: none of the %d postings read is a posting", len(hits))
	}
	return jobs, nil
}

// eightyUTMParams are the tracking parameters the board appends to every apply link; the
// employer's own link is kept without them.
var eightyUTMParams = []string{"utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term"}

func eightyApplyURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	q := u.Query()
	for _, p := range eightyUTMParams {
		q.Del(p)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// eightyEmploymentType maps the role types when they name one kind of work; several, or only
// ones the vocabulary lacks (Volunteering, Other), state nothing.
func eightyEmploymentType(types []string) string {
	var out string
	for _, t := range types {
		var v string
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "full-time":
			v = "full_time"
		case "part-time":
			v = "part_time"
		case "internship":
			v = "internship"
		case "fellowship":
			v = "fellowship"
		default:
			continue
		}
		if out != "" && out != v {
			return ""
		}
		out = v
	}
	return out
}

// eightyNotAJob reports whether every role type of the record is one that is no job: a course
// or a grant.
func eightyNotAJob(types []string) bool {
	if len(types) == 0 {
		return false
	}
	for _, t := range types {
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "course", "funding":
		default:
			return false
		}
	}
	return true
}

// eightyPostedAt is posted_at, except where it is the index's placeholder: about half the
// records carry January 2022 whatever their age, so a posted_at long before the record was
// created is replaced by created_at.
func eightyPostedAt(h eightyHit) *time.Time {
	at := h.PostedAt
	if at <= 0 || h.CreatedAt-at > 30*24*3600 {
		at = h.CreatedAt
	}
	if at <= 0 {
		return nil
	}
	t := time.Unix(at, 0).UTC()
	return NotFuture(&t)
}

// unreadable reports a record that would be a posting but for a missing title or employer: the
// exclusions (evergreen, course or grant, closed) are decisions, this is a hole in the data.
func (h eightyHit) unreadable(now time.Time) bool {
	if h.ObjectID == "" || h.Evergreen || eightyNotAJob(h.TagsRoleType) || h.closed(now) {
		return false
	}
	return strings.TrimSpace(h.Title) == "" || strings.TrimSpace(h.CompanyName) == ""
}

// closeDay is the calendar day (UTC) a record closes on, nil when it states none.
func (h eightyHit) closeDay() *time.Time {
	if h.ClosesAt == nil || *h.ClosesAt <= 0 {
		return nil
	}
	y, m, d := time.Unix(*h.ClosesAt, 0).UTC().Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &day
}

// closed reports a record whose closing day has passed.
func (h eightyHit) closed(now time.Time) bool {
	day := h.closeDay()
	return day != nil && day.Before(now.UTC().Truncate(24*time.Hour))
}

// toJob maps a record, or reports false for one that is not a posting: a curated list page
// (evergreen), a course or grant, one past its closing date, or one missing an essential field.
func (h eightyHit) toJob(now time.Time) (Job, bool) {
	title, company := strings.TrimSpace(h.Title), strings.TrimSpace(h.CompanyName)
	if h.ObjectID == "" || title == "" || company == "" || h.Evergreen || eightyNotAJob(h.TagsRoleType) {
		return Job{}, false
	}
	if h.closed(now) {
		return Job{}, false
	}
	var countries []string
	for _, c := range h.TagsCountry {
		if !strings.Contains(c, "(Confirmed Visas)") {
			countries = append(countries, c)
		}
	}
	remote := false
	for _, t := range h.TagsLocationType {
		remote = remote || strings.EqualFold(strings.TrimSpace(t), "remote")
	}
	job := Job{
		ExternalID:          h.ObjectID,
		URL:                 fmt.Sprintf(eightyJobURL, url.QueryEscape(h.ObjectID)),
		Title:               title,
		Company:             company,
		Location:            distinctJoin(h.CardLocations, "; ", func(s string) string { return s }),
		Countries:           countriesFromCodes(countries),
		Description:         sanitizeHTML(h.DescriptionShort),
		Remote:              remote,
		WorkMode:            workModeFromRemote(remote),
		EmploymentType:      eightyEmploymentType(h.TagsRoleType),
		PostedAt:            eightyPostedAt(h),
		ApplicationDeadline: h.closeDay(),
	}
	if target := eightyApplyURL(h.URLExternal); target != "" {
		job.ApplyMethod, job.ExternalApplyURL = ApplyExternal, target
	}
	return job, true
}
