package sources

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// startupjobsNow is the fake clock: the evening of the day the real sitemap index fixture was
// generated (its posting files carry lastmod 2026-10-14T03:00:23Z..03:00:51Z).
var startupjobsNow = time.Date(2026, 10, 14, 22, 0, 0, 0, time.UTC)

// startupjobsSince is where the window starts at that hour: the sitemap is older than the
// window span, so the window reaches back the span and no further.
var startupjobsSince = startupjobsNow.Add(-startupjobsWindowSpan).Unix()

// startupjobsFakeIndex stands in for the Algolia index. It evaluates the adapter's created_at_i
// numeric filters and objectID filters over its records and enforces the limits measured live: a
// page longer than the index allows is cut to that without a word, and nothing past the 500th hit
// of a query is served — asking for it is a 400, exactly as Algolia answers it.
type startupjobsFakeIndex struct {
	pageSize      int // the longest page; 0 is startupjobsPageSize
	mu            sync.Mutex
	records       []map[string]any // the real hit shape, objectID/path/created_at_i varied
	queries       int
	failOnQuery   int  // 1-based query number to fail with a 503; 0 never
	notExhaustive bool // report every count as an estimate
	gotHeaders    map[string]string
	gotURL        string
	lowestBound   int64 // the smallest created_at_i>= bound any query asked for
}

func (f *startupjobsFakeIndex) PostJSONWithHeaders(_ context.Context, url string, headers map[string]string, body, v any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries++
	f.gotHeaders, f.gotURL = headers, url
	if f.queries == f.failOnQuery {
		return &StatusError{Method: http.MethodPost, Code: http.StatusServiceUnavailable, URL: url}
	}
	q := body.(startupjobsQuery)
	for _, nf := range q.NumericFilters {
		if b, ok := strings.CutPrefix(nf, "created_at_i>="); ok {
			if n, _ := strconv.ParseInt(b, 10, 64); f.lowestBound == 0 || n < f.lowestBound {
				f.lowestBound = n
			}
		}
	}
	perPage := min(q.HitsPerPage, cmp.Or(f.pageSize, startupjobsPageSize))
	var ids map[string]bool
	if q.Filters != "" {
		ids = map[string]bool{}
		for _, clause := range strings.Split(q.Filters, " OR ") {
			id, ok := strings.CutPrefix(clause, "objectID:")
			if !ok {
				return fmt.Errorf("fake: unexpected filter clause %q", clause)
			}
			ids[id] = true
		}
	}
	var matched []map[string]any
	for _, r := range f.records {
		if ids != nil && !ids[r["objectID"].(string)] {
			continue
		}
		if startupjobsFakeMatches(r["created_at_i"].(float64), q.NumericFilters) {
			matched = append(matched, r)
		}
	}
	page := []map[string]any{}
	if perPage > 0 {
		start := q.Page * perPage
		if start >= startupjobsWindow {
			return &StatusError{Method: http.MethodPost, Code: http.StatusBadRequest, URL: url}
		}
		if end := min(start+perPage, len(matched), startupjobsWindow); start < end {
			page = matched[start:end]
		}
	}
	raw, err := json.Marshal(map[string]any{
		"hits": page, "nbHits": len(matched), "page": q.Page, "hitsPerPage": perPage,
		"exhaustiveNbHits": !f.notExhaustive,
	})
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func startupjobsFakeMatches(created float64, filters []string) bool {
	for _, f := range filters {
		switch {
		case strings.HasPrefix(f, "created_at_i>="):
			n, _ := strconv.ParseFloat(strings.TrimPrefix(f, "created_at_i>="), 64)
			if created < n {
				return false
			}
		case strings.HasPrefix(f, "created_at_i<"):
			n, _ := strconv.ParseFloat(strings.TrimPrefix(f, "created_at_i<"), 64)
			if created >= n {
				return false
			}
		default:
			panic("fake: unexpected filter " + f)
		}
	}
	return true
}

// startupjobsRealHits returns the two hits of a real index page (testdata, captured live).
func startupjobsRealHits(t *testing.T) []map[string]any {
	t.Helper()
	raw := []byte(readFixture(t, "testdata/startupjobs_algolia_page.json"))
	var page struct {
		Hits []map[string]any `json:"hits"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	return page.Hits
}

// startupjobsRecord clones the real Fonzi hit under a new id, creation time, title and employer.
func startupjobsRecord(t *testing.T, id int, created int64, title, company string) map[string]any {
	t.Helper()
	r := map[string]any{}
	for k, v := range startupjobsRealHits(t)[0] {
		r[k] = v
	}
	r["objectID"] = strconv.Itoa(id)
	r["path"] = fmt.Sprintf("/posting-%d", id)
	r["created_at_i"] = float64(created)
	r["title"] = title
	r["company_name"] = company
	return r
}

// startupjobsFakeFeed serves the real sitemap index fixture, the first posting file built from
// the given postings in the real file's shape, and the other five posting files empty.
type startupjobsFakeFeed struct {
	posts   []string // posting URLs listed in posts.xml.gz
	fail    string   // a URL to fail
	lastMod string   // overrides every posting file's lastmod when set
}

func (f startupjobsFakeFeed) GetXML(_ context.Context, url string, v any) error {
	if url == f.fail {
		return &StatusError{Method: http.MethodGet, Code: http.StatusBadGateway, URL: url}
	}
	var raw []byte
	switch {
	case url == startupjobsSitemapIndex:
		b, err := os.ReadFile("testdata/startupjobs_sitemap_index.xml")
		if err != nil {
			return err
		}
		if f.lastMod != "" {
			b = []byte(strings.ReplaceAll(string(b), "2026-10-14T03:00", f.lastMod))
		}
		raw = b
	case strings.HasSuffix(url, "/posts.xml.gz"):
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		for _, u := range f.posts {
			fmt.Fprintf(&b, `<url><loc>%s</loc><lastmod>2026-10-14T03:00:26+00:00</lastmod><changefreq>weekly</changefreq><priority>0.5</priority></url>`, u)
		}
		b.WriteString(`</urlset>`)
		raw = []byte(b.String())
	case strings.Contains(url, "/posts"):
		raw = []byte(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"></urlset>`)
	default:
		return fmt.Errorf("fake: the adapter must read only posting sitemaps, asked for %s", url)
	}
	return xml.Unmarshal(raw, v)
}

// startupjobsFakeSite serves the homepage and posting pages from testdata, and records every
// URL asked for. status overrides a URL's answer with a bare status code.
type startupjobsFakeSite struct {
	mu      sync.Mutex
	home    []byte
	posting []byte
	status  map[string]int
	asked   []string
	// hangAfter is the number of posting pages served promptly; every later one takes hangFor
	// to answer the same page (or fails, if the context ends first): a slow page read.
	hangAfter int
	hangFor   time.Duration
}

func newStartupjobsFakeSite(t *testing.T) *startupjobsFakeSite {
	t.Helper()
	home := []byte(readFixture(t, "testdata/startupjobs_home.html"))
	posting := []byte(readFixture(t, "testdata/startupjobs_posting.html"))
	return &startupjobsFakeSite{home: home, posting: posting, status: map[string]int{}}
}

func (s *startupjobsFakeSite) GetHTML(ctx context.Context, url string) (*html.Node, error) {
	s.mu.Lock()
	s.asked = append(s.asked, url)
	code := s.status[url]
	s.mu.Unlock()
	if code != 0 {
		return nil, &StatusError{Method: http.MethodGet, Code: code, URL: url}
	}
	if url == startupjobsBaseURL+"/" {
		return html.Parse(bytes.NewReader(s.home))
	}
	s.mu.Lock()
	s.hangAfter--
	hang := s.hangAfter < 0 && s.hangFor > 0
	s.mu.Unlock()
	if hang {
		select {
		case <-time.After(s.hangFor):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return html.Parse(bytes.NewReader(s.posting))
}

func (s *startupjobsFakeSite) postingsAsked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, u := range s.asked {
		if u != startupjobsBaseURL+"/" {
			out = append(out, u)
		}
	}
	slices.Sort(out)
	return out
}

// newStartupjobsTest wires the adapter over the fakes with the fake clock and a backlog pick
// that always reads the first (newest) chunk.
func newStartupjobsTest(site *startupjobsFakeSite, feed startupjobsFakeFeed, idx *startupjobsFakeIndex, maxNew int) startupjobs {
	s := NewStartupJobs(site, feed, idx, maxNew).(startupjobs)
	s.now = func() time.Time { return startupjobsNow }
	s.pick = func(int) int { return 0 }
	return s
}

// The search key is a secured key with a validUntil a few hours out, so it is read from the
// homepage every run; a markup change must fail loudly rather than fall back to anything.
func TestStartupJobsReadsTheAlgoliaIndexFromTheHomepage(t *testing.T) {
	site := newStartupjobsFakeSite(t)
	root, err := html.Parse(bytes.NewReader(site.home))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := startupjobsIndexFromHome(root)
	if err != nil {
		t.Fatalf("startupjobsIndexFromHome: %v", err)
	}
	want := startupjobsIndex{AppID: "4CQMTMMK73", APIKey: "test-secured-search-key", Index: "Post_production"}
	if idx != want {
		t.Errorf("index = %+v, want %+v", idx, want)
	}

	for name, page := range map[string]string{
		"no tags":         `<html><head><title>x</title></head></html>`,
		"hostile app id":  strings.Replace(string(site.home), `content="4CQMTMMK73"`, `content="evil.example/x"`, 1),
		"hostile index":   strings.Replace(string(site.home), `content="Post_production"`, `content="../keys"`, 1),
		"missing api key": strings.Replace(string(site.home), `name="current-algolia-api-key-search"`, `name="other"`, 1),
	} {
		root := parseHTML(t, page)
		if _, err := startupjobsIndexFromHome(root); err == nil {
			t.Errorf("%s: want an error, got none", name)
		}
	}
}

func TestStartupJobsMapsARealHit(t *testing.T) {
	raw := []byte(readFixture(t, "testdata/startupjobs_algolia_page.json"))
	var res startupjobsResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 2 || !res.ExhaustiveNbHits {
		t.Fatalf("fixture decoded to %d hits (exhaustive=%v), want 2 exhaustive", len(res.Hits), res.ExhaustiveNbHits)
	}

	job, ok := res.Hits[0].toJob()
	if !ok {
		t.Fatal("the Fonzi hit must map")
	}
	if job.ExternalID != "8724966" || job.URL != "https://startup.jobs/senior-software-engineer-fonzi-8724966" {
		t.Errorf("identity = %q %q", job.ExternalID, job.URL)
	}
	if job.Title != "Senior Software Engineer" || job.Company != "Fonzi" || job.Location != "San Francisco, United States" {
		t.Errorf("title/company/location = %q / %q / %q", job.Title, job.Company, job.Location)
	}
	if job.WorkMode != "onsite" || job.Remote || job.EmploymentType != "full_time" {
		t.Errorf("work mode %q remote %v employment %q, want onsite/false/full_time", job.WorkMode, job.Remote, job.EmploymentType)
	}
	if !slices.Equal(job.Countries, []string{"us"}) {
		t.Errorf("countries = %v, want [us]", job.Countries)
	}
	if job.SalaryMin == nil || *job.SalaryMin != 150000 || job.SalaryMax == nil || *job.SalaryMax != 400000 ||
		job.SalaryCurrency != "USD" || job.SalaryPeriod != "year" {
		t.Errorf("salary = %v-%v %s/%s, want 150000-400000 USD/year", job.SalaryMin, job.SalaryMax, job.SalaryCurrency, job.SalaryPeriod)
	}
	if job.PostedAt != nil {
		t.Errorf("PostedAt = %v; the index states no posting date worth trusting", job.PostedAt)
	}

	// McGill states a currency and an interval but no amount: no salary at all.
	mcgill, ok := res.Hits[1].toJob()
	if !ok {
		t.Fatal("the McGill hit must map")
	}
	if mcgill.SalaryMin != nil || mcgill.SalaryMax != nil || mcgill.SalaryCurrency != "" {
		t.Errorf("McGill salary = %v-%v %q, want none", mcgill.SalaryMin, mcgill.SalaryMax, mcgill.SalaryCurrency)
	}
	if !slices.Equal(mcgill.Countries, []string{"ca"}) {
		t.Errorf("McGill countries = %v, want [ca]", mcgill.Countries)
	}
}

// startup.jobs files some German employers as "bei <Name>", the preposition its title parser
// left in; the employer must key under its own name so its ATS twin is found.
func TestStartupJobsDropsTheGermanBeiFromTheCompany(t *testing.T) {
	for in, want := range map[string]string{
		"bei Menlo Systems GmbH": "Menlo Systems GmbH",
		"bei  zollsoft GmbH":     "zollsoft GmbH",
		"bei ":                   "bei ",
		"Bei Mir Bistro":         "Bei Mir Bistro",
		"beitragsservice":        "beitragsservice",
		"Fonzi":                  "Fonzi",
	} {
		if got := startupjobsCompany(in); got != want {
			t.Errorf("startupjobsCompany(%q) = %q, want %q", in, got, want)
		}
	}
	hit := startupjobsHit{ObjectID: "10987738", Path: "/physiker-bei-menlo-systems-gmbh-10987738", Title: "Physiker", CompanyName: "bei Menlo Systems GmbH"}
	job, ok := hit.toJob()
	if !ok || job.Company != "Menlo Systems GmbH" {
		t.Errorf("toJob company = %q (ok=%v), want Menlo Systems GmbH", job.Company, ok)
	}
}

// The real sitemap: the index names posting files beside companies, roles, locations...; a
// posting URL ends in the posting id the index keys it on; and the sitemap's generation is the
// OLDEST posting file's lastmod.
func TestStartupJobsReadsTheRealSitemap(t *testing.T) {
	raw := []byte(readFixture(t, "testdata/startupjobs_sitemap_posts.xml"))
	var doc sitemapDoc
	if err := xml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, u := range doc.URLs {
		ids = append(ids, startupjobsPostingID(u.Loc))
	}
	if want := []string{"10323575", "10323576", "10323577", "10442138", "10442139"}; !slices.Equal(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
	for _, bad := range []string{"https://startup.jobs/companies/fonzi", "https://evil.example/x-123", "https://startup.jobs/a/b-12"} {
		if id := startupjobsPostingID(bad); id != "" {
			t.Errorf("startupjobsPostingID(%q) = %q, want none", bad, id)
		}
	}

	feed := startupjobsFakeFeed{posts: []string{"https://startup.jobs/senior-software-engineer-fonzi-8724966"}}
	s := newStartupjobsTest(newStartupjobsFakeSite(t), feed, &startupjobsFakeIndex{}, 0)
	listed, generated, err := s.sitemap(context.Background())
	if err != nil {
		t.Fatalf("sitemap: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != "8724966" {
		t.Errorf("listed = %+v", listed)
	}
	if want := time.Date(2026, 10, 14, 3, 0, 23, 0, time.UTC); !generated.Equal(want) {
		t.Errorf("generated = %s, want the oldest posting file's %s", generated, want)
	}

	// A posting file that fails is a sixth of the catalogue, not an empty one.
	feed.fail = "https://cdn.startup.jobs/sitemaps/startupjobs/posts3.xml.gz"
	s = newStartupjobsTest(newStartupjobsFakeSite(t), feed, &startupjobsFakeIndex{}, 0)
	if _, _, err := s.sitemap(context.Background()); err == nil {
		t.Error("a failed posting sitemap must fail the run")
	}
}

// The window walk must read everything since the sitemap through a window of 500, narrowing
// whatever overflows it. The records are bunched the way the real index is — a dense recent
// hour, a sparser rest of the window — so slices are both narrowed and widened. A page shorter
// than the one asked for, as the index answers since it cut its longest, loses none of them.
func TestStartupJobsWalkReadsEveryPostingThroughTheWindow(t *testing.T) {
	now := startupjobsNow.Unix()
	var records []map[string]any
	for i := range 1300 {
		created := now - int64(i*4) // 900 inside the last hour
		if i >= 900 {
			created = startupjobsSince + int64(i-900)*25 // the rest of the window
		}
		records = append(records, startupjobsRecord(t, 9000000+i, created, "Backend Engineer", "Acme"))
	}
	records = append(records, startupjobsRecord(t, 1, startupjobsSince-1, "Older", "Acme")) // before the window

	for _, tc := range []struct{ pageSize, budget int }{
		{startupjobsPageSize, startupjobsQueryBudget},
		{startupjobsPageSize / 5, 1000},
	} {
		idx := &startupjobsFakeIndex{records: records, pageSize: tc.pageSize}
		s := newStartupjobsTest(newStartupjobsFakeSite(t), startupjobsFakeFeed{}, idx, 0)
		hits, err := s.walk(context.Background(), startupjobsIndex{AppID: "4CQMTMMK73", APIKey: "k", Index: "Post_production"},
			startupjobsSince, now, &startupjobsBudget{left: tc.budget})
		if err != nil {
			t.Fatalf("walk over pages of %d: %v", tc.pageSize, err)
		}
		if len(hits) != 1300 {
			t.Fatalf("walk over pages of %d read %d postings, want the 1300 in the window", tc.pageSize, len(hits))
		}
		ids := map[string]bool{}
		for _, h := range hits {
			if ids[h.ObjectID] || h.ObjectID == "1" {
				t.Fatalf("posting %s read twice or from before the window", h.ObjectID)
			}
			ids[h.ObjectID] = true
		}
	}
}

// More than 500 postings created in one second cannot be read through the window, and no
// narrower filter exists. Reading the first 500 and calling the slice complete is the silent
// truncation a source-scoped sweep turns into a mass close, so the crawl must fail instead.
func TestStartupJobsWalkFailsOnASecondItCannotNarrow(t *testing.T) {
	var records []map[string]any
	for i := range 600 {
		records = append(records, startupjobsRecord(t, 9000000+i, 1791936000, "Backend Engineer", "Acme"))
	}
	s := newStartupjobsTest(newStartupjobsFakeSite(t), startupjobsFakeFeed{}, &startupjobsFakeIndex{records: records}, 0)
	hits, err := s.walk(context.Background(), startupjobsIndex{AppID: "a", APIKey: "k", Index: "i"},
		startupjobsSince-86400, startupjobsNow.Unix(), &startupjobsBudget{left: 1000})
	if err == nil {
		t.Fatalf("walk returned %d postings from a slice it could not read whole; want an error", len(hits))
	}
	if !strings.Contains(err.Error(), "cannot be narrowed") {
		t.Errorf("error = %v, want the narrowing diagnosis", err)
	}
}

// An answer that holds fewer ids than it was asked for loses none of them: the lookup asks again
// for as many as it holds, and ends with its queries rather than failing the run.
func TestStartupJobsBacklogFollowsAShorterAnswer(t *testing.T) {
	var records []map[string]any
	var backlog []string
	for i := range 40 {
		records = append(records, startupjobsRecord(t, 9000000+i, startupjobsSince-86400, "Backend Engineer", "Acme"))
		backlog = append(backlog, strconv.Itoa(9000000+i))
	}
	s := newStartupjobsTest(newStartupjobsFakeSite(t), startupjobsFakeFeed{}, &startupjobsFakeIndex{records: records, pageSize: 10}, 0)
	for queries, want := range map[int]int{5: 40, 3: 20} {
		hits, err := s.lookupBacklog(context.Background(), startupjobsIndex{AppID: "a", APIKey: "k", Index: "i"},
			backlog, &startupjobsBudget{left: queries})
		if err != nil || len(hits) != want {
			t.Errorf("%d queries read %d postings (%v), want %d", queries, len(hits), err, want)
		}
	}
}

// An estimated count proves nothing about whether a slice was read whole.
func TestStartupJobsWalkRefusesAnEstimatedCount(t *testing.T) {
	idx := &startupjobsFakeIndex{
		records:       []map[string]any{startupjobsRecord(t, 9000000, startupjobsSince+10, "Backend Engineer", "Acme")},
		notExhaustive: true,
	}
	s := newStartupjobsTest(newStartupjobsFakeSite(t), startupjobsFakeFeed{}, idx, 0)
	_, err := s.walk(context.Background(), startupjobsIndex{AppID: "a", APIKey: "k", Index: "i"},
		startupjobsSince, startupjobsNow.Unix(), &startupjobsBudget{left: 10})
	if err == nil || !strings.Contains(err.Error(), "estimated") {
		t.Fatalf("err = %v, want the estimated-count refusal", err)
	}
}

// The window reaches back its span — unless the sitemap is fresher than that, when it reaches
// back only to an hour before the sitemap was written: the sitemap holds the rest.
func TestStartupJobsWindowReachesBackToTheSitemapOrTheSpan(t *testing.T) {
	for _, tc := range []struct {
		now  time.Time
		want time.Time
	}{
		{startupjobsNow, startupjobsNow.Add(-startupjobsWindowSpan)},
		{time.Date(2026, 10, 14, 4, 0, 0, 0, time.UTC), time.Date(2026, 10, 14, 2, 0, 23, 0, time.UTC)},
	} {
		feed, idx := startupjobsCatalogue(t)
		s := newStartupjobsTest(newStartupjobsFakeSite(t), feed, idx, 0)
		s.now = func() time.Time { return tc.now }
		if _, err := s.crawl(context.Background(), func(string) bool { return false }); err != nil {
			t.Fatalf("crawl at %s: %v", tc.now, err)
		}
		if idx.lowestBound != tc.want.Unix() {
			t.Errorf("at %s the window reached back to %d, want %d (%s)", tc.now, idx.lowestBound, tc.want.Unix(), tc.want)
		}
	}
}
