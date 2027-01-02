package sources

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
)

// tyomarkkinatori adapts Job Market Finland (tyomarkkinatori.fi), the Finnish national job portal
// run by KEHA-keskus. Like the other national feeds (jobdanmark/jobnet/jobtech) it is boardless and
// an aggregator (every posting carries its own employer), and it covers every sector: the
// downstream dictionaries and the enrich non-tech gate decide relevance, not the adapter.
//
// The catalogue is served by a same-origin JSON API behind a rewriting gateway (found by capturing
// the search SPA's own XHR):
//   - list:   POST /api/jobpostingfulltext/search/v2/search. An empty query returns the whole
//     catalogue freshest-first, but the list item omits the posting body.
//   - detail: GET /api/jobposting-new/v1/public/jobpostings/{id}. The body (plain or markdown), the
//     authoritative employer name, and the publish date.
//
// The search is a thin Elasticsearch proxy that hard-caps deep paging at
// (pageNumber*pageSize)+pageSize <= 10000 (the max_result_window), and the whole portal exceeds
// that. So the crawl SHARDS by region (every region's slice is well under the window and pages
// fully) and dedups the ids a multi-region posting returns in several shards. Region assignment is
// stable across runs, so a posting ingested via a region shard stays reachable via the same shard,
// which keeps the post-run unseen sweep from false-closing the tail (a single freshest-10k sweep
// would age out the oldest open postings and close them). Region-less postings (rare, fully foreign
// with no Finnish municipality) never enter the catalogue: a coverage gap, not a false-close.
//
// Detail is the expensive fan-out (one request per posting), so the adapter is a HydratingSource:
// FetchNew fetches a posting's detail only when the catalogue does not already have it, refreshing
// a seen posting's liveness without a detail request (see nofluffjobs).
//
// The detail endpoint rate-limits under sustained load (a 403 after a few hundred requests on a
// cold start). So hydration is GRADUAL: the first 403 latches off further detail requests for the
// rest of the run, and an un-hydrated posting is deferred by its identity (not stored
// description-less), so a later run hydrates it once the limit has cooled. In steady state only the
// daily delta needs a detail request.
type tyomarkkinatori struct {
	http JSONGetPoster
}

const (
	tmtSearchURL = "https://tyomarkkinatori.fi/api/jobpostingfulltext/search/v2/search"
	tmtDetailURL = "https://tyomarkkinatori.fi/api/jobposting-new/v1/public/jobpostings/%s"
	// tmtPublicURL is the human-facing posting page (the API urls are not browsable). The trailing
	// segment is the display language, chosen to match the description we picked.
	tmtPublicURL = "https://tyomarkkinatori.fi/henkiloasiakkaat/avoimet-tyopaikat/%s/%s"
	// tmtPageSize is the API's per-page maximum; tmtMaxPage is its pageNumber ceiling. Their
	// product stays under the 10000-item deep-paging window, and every region shard is smaller
	// still, so a shard always pages to exhaustion before either bound bites.
	tmtPageSize = 90
	tmtMaxPage  = 100
	// tmtMinShare is how much of a stated total a listing must name: each region of its own, and all
	// of them together of the portal's, 48 of whose 8,459 postings had no region on 2027-01-02.
	tmtMinShare = 0.95
	// tmtDetailWorkers bounds the detail fan-out. It is gentler than the shared default because
	// the detail endpoint rate-limits (403) under sustained load; a lower concurrency hydrates
	// more postings before the 403 latch trips, and the latch stops the rest for the run.
	tmtDetailWorkers = 4
)

// tmtRegions is the fixed set of Finnish region (maakunta) codes the search filters on: the
// mainland regions plus Åland (21). The two vacant codes (03, 20) are omitted: a region with no
// posting fails the crawl (see listRegion). A posting is matched into a region via its municipality,
// so the shards over-cover the catalogue (a multi-region posting appears in several), which the
// id-dedup in listAll collapses.
var tmtRegions = []string{
	"01", "02", "04", "05", "06", "07", "08", "09", "10",
	"11", "12", "13", "14", "15", "16", "17", "18", "19", "21",
}

// NewTyomarkkinatori builds the Job Market Finland adapter over the given POST+GET JSON client.
func NewTyomarkkinatori(c JSONGetPoster) Source { return tyomarkkinatori{http: c} }

func (tyomarkkinatori) Provider() string { return "tyomarkkinatori" }

// tyomarkkinatori is a national portal with one global feed, so its config entry carries no board.
func (tyomarkkinatori) Boardless() {}

// tyomarkkinatori aggregates postings from many employers, so it stays in the source facet.
func (tyomarkkinatori) Aggregator() {}

// fullCatalog: listAll fails unless every region shard was read to its end and the shards together
// reach the portal's stated total, so a posting it did not see is gone. On 2027-01-02 the portal had
// archived all 95 sampled postings unseen for over two days, and none of 12 listed ones; the
// company-scoped close alone had left 7,755 such rows open.
func (tyomarkkinatori) FullCatalog() {}

// tmtLang is a Finnish public-sector multilingual value: a map of ISO-639-1 code → text, present
// for whichever languages the employer filled in ("fi", "sv", "en", commonly just one).
type tmtLang map[string]string

// tmtLangOrder is the preference order pick/lang walk: English first (this is an English-facing
// aggregator), then Finnish, then Swedish (Finland's second official language).
var tmtLangOrder = []string{"en", "fi", "sv"}

// pick returns the best-available text: the first non-empty value in tmtLangOrder, then any other
// language present, else "".
func (m tmtLang) pick() string {
	for _, k := range tmtLangOrder {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	for _, v := range m {
		if v := strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// lang returns the language code pick would draw from, so the public URL's language segment
// matches the text shown. It defaults to "fi" for an empty value (the portal's primary language).
func (m tmtLang) lang() string {
	for _, k := range tmtLangOrder {
		if strings.TrimSpace(m[k]) != "" {
			return k
		}
	}
	for k, v := range m {
		if strings.TrimSpace(v) != "" {
			return k
		}
	}
	return "fi"
}

// tmtSearchBody is the POST search request. An empty query with a single-region filter returns
// that region's whole slice freshest-first (sorting LATEST).
type tmtSearchBody struct {
	Query   string     `json:"query"`
	Filters tmtFilters `json:"filters"`
	Paging  tmtPaging  `json:"paging"`
	Sorting string     `json:"sorting"`
}

type tmtFilters struct {
	Regions []string `json:"regions"`
}

type tmtPaging struct {
	PageNumber int `json:"pageNumber"`
	PageSize   int `json:"pageSize"`
}

// tmtSearchResponse is one search page: content is the postings, lastPage is how many pages the
// query has (the first is page 0).
type tmtSearchResponse struct {
	Content       []tmtListItem `json:"content"`
	LastPage      int           `json:"lastPage"`
	TotalElements int           `json:"totalElements"`
}

// tmtListItem is one list posting. It carries the id, a multilingual title, the employer, the
// location (the only place municipality labels appear — the detail exposes only their codes), and
// the publish date. The body is not in the list; it comes from the detail.
type tmtListItem struct {
	ID       string  `json:"id"`
	Title    tmtLang `json:"title"`
	Employer struct {
		OwnerName       tmtLang `json:"ownerName"`
		OwnerOfficeName string  `json:"ownerOfficeName"`
	} `json:"employer"`
	Location    tmtListLocation `json:"location"`
	PublishDate string          `json:"publishDate"`
}

// tmtListLocation holds the geographic fields the list exposes: municipalities carry their own
// labels (unlike the detail, which has only codes), so the free-text location is built from here.
type tmtListLocation struct {
	ForeignCountry bool `json:"foreignCountry"`
	Municipalities []struct {
		Label tmtLang `json:"label"`
	} `json:"municipalities"`
}

// text builds the free-text location from the municipality labels, appending "Finland" for a
// domestic posting so the geo dictionary resolves the country (a foreign posting keeps only its
// municipality text, which carries its own country).
func (l tmtListLocation) text() string {
	parts := make([]string, 0, len(l.Municipalities)+1)
	for _, m := range l.Municipalities {
		if s := m.Label.pick(); s != "" {
			parts = append(parts, s)
		}
	}
	if !l.ForeignCountry {
		parts = append(parts, "Finland")
	}
	return joinNonEmpty(parts...)
}

// Fetch is the full-hydration crawl (each posting completed with its detail), the fallback for
// callers that do not drive incremental hydration. FetchNew is the hydrating path used by ingest.
func (s tyomarkkinatori) Fetch(ctx context.Context, _ CompanyEntry) ([]Job, error) {
	items, err := s.listAll(ctx)
	if err != nil {
		return nil, err
	}
	var limited atomic.Bool
	return fetchDetails(items, tmtDetailWorkers, func(it tmtListItem) (Job, bool) {
		return s.hydrate(ctx, it, nil, &limited)
	}), nil
}

// FetchNew is the hydrating crawl: it lists every region shard, but fetches a posting's detail
// (the body the list omits) only for a posting the catalogue does not already have — seen reports
// whether an id is already ingested. A seen posting yields the list-only job flagged SeenRefresh
// (liveness refresh, no detail request, content preserved); an unseen posting is hydrated with
// its detail; a single detail failure is isolated (logged, falling back to list-only).
func (s tyomarkkinatori) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	items, err := s.listAll(ctx)
	if err != nil {
		return nil, err
	}
	var limited atomic.Bool
	return fetchDetails(items, tmtDetailWorkers, func(it tmtListItem) (Job, bool) {
		return s.hydrate(ctx, it, seen, &limited)
	}), nil
}

// hydrate maps one list item to a Job. A seen posting is refreshed (SeenRefresh, no detail
// request). An unseen posting is hydrated with its detail — except once the detail endpoint has
// rate-limited this run (limited latched by an earlier 403), an unseen posting is DEFERRED for a
// later run to hydrate. Its stored row, if any, still counts as listed: one stored list-only reads
// as unseen here, and would close while the portal names it. A non-403
// detail failure falls back to list-only so a genuinely broken detail does not lose the posting.
// A nil seen forces hydration for every posting (the Fetch path).
func (s tyomarkkinatori) hydrate(ctx context.Context, it tmtListItem, seen func(string) bool, limited *atomic.Bool) (Job, bool) {
	base, ok := it.toJob()
	if !ok {
		// 24 of 8,409 listed postings showed no employer on 2027-01-02. There is nothing to store,
		// but a row stored before the employer was hidden is still open.
		return deferredDetail(it.ID, "", ""), true
	}
	if seen != nil && seen(it.ID) {
		// Already ingested: refresh liveness only. Re-upserting content would wipe the
		// description/facets hydrated when the posting was new (an empty body re-derives to
		// empty facets). base carries just the identity fields.
		base.SeenRefresh = true
		return base, true
	}
	if limited.Load() {
		return deferredDetail(base.ExternalID, base.URL, base.Company), true
	}
	d, ok, rateLimited := s.detail(ctx, it.ID)
	if rateLimited {
		limited.Store(true)
		return deferredDetail(base.ExternalID, base.URL, base.Company), true
	}
	if !ok {
		log.Printf("tyomarkkinatori: detail %q failed; ingesting list-only", it.ID)
		return base, true
	}
	return d.apply(base), true
}

// listAll pages every region shard and returns the deduplicated list items. A multi-region
// posting is kept once (first shard wins). Any shard failing fails the crawl, and so does a set of
// shards short of the portal's own total: the source is swept by source, so a listing missing a
// region would close every posting in it.
func (s tyomarkkinatori) listAll(ctx context.Context) ([]tmtListItem, error) {
	whole, err := s.search(ctx, []string{}, 0)
	if err != nil {
		return nil, err
	}
	var items []tmtListItem
	seen := make(map[string]bool)
	for _, region := range tmtRegions {
		shard, err := s.listRegion(ctx, region)
		if err != nil {
			return nil, err
		}
		items = append(items, tmtUnseen(shard, seen)...)
	}
	if tmtShort(len(items), whole.TotalElements) {
		return nil, fmt.Errorf("tyomarkkinatori: the region shards name %d of the %d postings the portal states", len(items), whole.TotalElements)
	}
	return items, nil
}

// tmtUnseen returns the items whose ids are not in seen yet, and adds them to it.
func tmtUnseen(items []tmtListItem, seen map[string]bool) []tmtListItem {
	var fresh []tmtListItem
	for _, it := range items {
		if it.ID == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		fresh = append(fresh, it)
	}
	return fresh
}

// tmtShort reports a listing that misses too much of the total its search states, or states none.
func tmtShort(named, stated int) bool {
	return stated == 0 || float64(named) < tmtMinShare*float64(stated)
}

// listRegion pages one region's slice freshest-first to its last page, each posting once. It fails
// on a slice short of the region's own total, so a small region's loss is not hidden by the
// portal's: on 2027-01-02 all 19 regions named exactly what they stated, from 100 postings (Åland)
// to 2,998. One page is under that tolerance in a large region, so a page that names nothing new
// before the last one, repeated or empty, fails it too.
func (s tyomarkkinatori) listRegion(ctx context.Context, region string) ([]tmtListItem, error) {
	var items []tmtListItem
	seen := make(map[string]bool)
	total := 0
	for page := 0; page <= tmtMaxPage; page++ {
		resp, err := s.search(ctx, []string{region}, page)
		if err != nil {
			return nil, err
		}
		if page == 0 {
			total = resp.TotalElements
		}
		fresh := tmtUnseen(resp.Content, seen)
		items = append(items, fresh...)
		if page+1 < resp.LastPage {
			if len(fresh) == 0 {
				return nil, fmt.Errorf("tyomarkkinatori: region %s page %d names no posting not already read", region, page)
			}
			continue
		}
		if tmtShort(len(items), total) {
			return nil, fmt.Errorf("tyomarkkinatori: region %s names %d of its %d postings", region, len(items), total)
		}
		return items, nil
	}
	return nil, fmt.Errorf("tyomarkkinatori: region %s reaches past the search's %d pages", region, tmtMaxPage)
}

// search reads one page of the catalogue, or of the given regions' part of it.
func (s tyomarkkinatori) search(ctx context.Context, regions []string, page int) (tmtSearchResponse, error) {
	body := tmtSearchBody{
		Filters: tmtFilters{Regions: regions},
		Paging:  tmtPaging{PageNumber: page, PageSize: tmtPageSize},
		Sorting: "LATEST",
	}
	var resp tmtSearchResponse
	if err := s.http.PostJSON(ctx, tmtSearchURL, body, &resp); err != nil {
		return resp, fmt.Errorf("tyomarkkinatori: search regions %v page %d: %w", regions, page, err)
	}
	return resp, nil
}

// toJob maps a list item to the list-only Job (no body): the identity, title, employer, location,
// and publish date. It returns ok=false for an item with no id (would collide on the dedup key),
// no title, or no employer (which would break the company slug). The URL is the public posting
// page in the title's language.
func (it tmtListItem) toJob() (Job, bool) {
	title := it.Title.pick()
	company := firstNonEmpty(it.Employer.OwnerName.pick(), strings.TrimSpace(it.Employer.OwnerOfficeName))
	if it.ID == "" || title == "" || company == "" {
		return Job{}, false
	}
	location := it.Location.text()
	return Job{
		ExternalID: it.ID,
		URL:        fmt.Sprintf(tmtPublicURL, it.ID, it.Title.lang()),
		Title:      title,
		Company:    company,
		Location:   location,
		Remote:     isRemote(location),
		PostedAt:   parseRFC3339(it.PublishDate),
	}, true
}

// tmtDetail is the per-posting detail payload (GET public/jobpostings/{id}). It carries the body
// (plain or markdown, flagged by descriptionsContentType), the authoritative employer name
// (owner.company, present even when the list hides it), and the publish date.
type tmtDetail struct {
	DescriptionsContentType string `json:"descriptionsContentType"`
	Position                struct {
		Title          tmtLang `json:"title"`
		JobDescription tmtLang `json:"jobDescription"`
	} `json:"position"`
	Owner struct {
		Company tmtLang `json:"company"`
	} `json:"owner"`
	Application struct {
		Published string `json:"published"`
	} `json:"application"`
}

// detail fetches a posting's detail. It returns ok=false on a failed request, and rateLimited=true
// specifically when the endpoint answered 403 (its rate-limit response) — the caller latches on
// that to stop hydrating for the rest of the run. Any other failure leaves rateLimited false so the
// caller falls back to list-only.
func (s tyomarkkinatori) detail(ctx context.Context, id string) (d tmtDetail, ok bool, rateLimited bool) {
	if err := s.http.GetJSON(ctx, fmt.Sprintf(tmtDetailURL, id), &d); err != nil {
		var se *StatusError
		if errors.As(err, &se) && se.Code == http.StatusForbidden {
			return tmtDetail{}, false, true
		}
		return tmtDetail{}, false, false
	}
	return d, true, false
}

// apply enriches a list-derived job with the detail payload: the rendered body becomes the
// description, and the detail's authoritative title/employer/publish date win over the list's
// (each only when present, so a sparse detail never blanks a good list value).
func (d tmtDetail) apply(base Job) Job {
	base.Description = tmtDescription(d.DescriptionsContentType, d.Position.JobDescription.pick())
	if t := d.Position.Title.pick(); t != "" {
		base.Title = t
	}
	if c := d.Owner.Company.pick(); c != "" {
		base.Company = c
	}
	if p := parseRFC3339(d.Application.Published); p != nil {
		base.PostedAt = p
	}
	return base
}

// tmtDescription renders a posting's description body into the sanitized HTML the catalogue
// stores. The body arrives as either plain text or CommonMark markdown, flagged by the detail's
// descriptionsContentType ("plain" or "markdown"):
//   - markdown is rendered (markdownToHTML), so "**bold**" and lists become real tags.
//   - plain text is escaped (it is literal, not HTML) with its newlines turned into <br> — the
//     postings lay out fields line by line ("Location: …\nWork mode: …"), and feeding plain text
//     through the CommonMark renderer would collapse those single newlines into spaces (soft
//     breaks) and merge the lines.
//
// An empty body yields "". The result is always sanitized.
func tmtDescription(contentType, body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	if strings.EqualFold(contentType, "markdown") {
		return sanitizeHTML(markdownToHTML(body))
	}
	return sanitizeHTML("<p>" + strings.ReplaceAll(html.EscapeString(body), "\n", "<br>") + "</p>")
}
