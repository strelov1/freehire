package sources

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// The fixtures are trimmed from live Algolia responses of the jobs.80000hours.org index fetched
// 2026-12-17 (five records, summaries shortened): an Ashby-hosted role, a Google Forms one dated
// with the index's placeholder, an evergreen list page, a course and a remote internship. home.html
// is the config object the board's page ships, cut to the four fields read.

type eightyFake struct {
	t       *testing.T
	mu      sync.Mutex
	queries []map[string]any
	// slices maps a facetFilter to a fixture; "" is the unfiltered query.
	files   map[string]string
	home    string
	failAll bool
	// driftAfterFirst, when set, is the nbHits every later unfiltered page-0 query reports.
	driftAfterFirst int
	unfilteredSeen  int
	nbHits          int // when set, overrides the unfiltered answer's nbHits (a larger index)
}

func (f *eightyFake) GetText(_ context.Context, u string) (string, error) {
	if u != eightyHomeURL || f.home == "" {
		return "", &StatusError{Method: "GET", Code: 404, URL: u}
	}
	b, err := os.ReadFile("testdata/eightythousandhours/" + f.home) //nolint:gosec // fixture name from the test table
	return string(b), err
}

func (f *eightyFake) PostJSONWithHeaders(_ context.Context, u string, headers map[string]string, body, v any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failAll {
		return &StatusError{Method: "POST", Code: 403, URL: u}
	}
	if u != "https://W6KM1UDIB3-dsn.algolia.net/1/indexes/jobs_prod/query" || headers["X-Algolia-API-Key"] == "" || headers["X-Algolia-Application-Id"] != "W6KM1UDIB3" {
		return fmt.Errorf("unexpected query %s %v", u, headers)
	}
	m := body.(map[string]any)
	f.queries = append(f.queries, m)
	filter := ""
	if ff, ok := m["facetFilters"].([][]string); ok {
		filter = ff[0][0]
	}
	page, _ := m["page"].(int)
	name, ok := f.files[fmt.Sprintf("%s#%d", filter, page)]
	if !ok {
		name, ok = f.files[filter]
	}
	if !ok {
		return fmt.Errorf("no fixture for filter %q", filter)
	}
	b, err := os.ReadFile("testdata/eightythousandhours/" + name) //nolint:gosec // fixture name from the test table
	if err != nil {
		f.t.Fatal(err)
	}
	if filter == "" && page == 0 {
		f.unfilteredSeen++
		if f.driftAfterFirst > 0 && f.unfilteredSeen > 1 {
			f.nbHits = f.driftAfterFirst
		}
	}
	if filter == "" && f.nbHits > 0 {
		var raw map[string]any
		_ = json.Unmarshal(b, &raw)
		raw["nbHits"] = f.nbHits
		b, _ = json.Marshal(raw)
	}
	return json.Unmarshal(b, v)
}

func newEightyFake(t *testing.T) *eightyFake {
	t.Helper()
	return &eightyFake{t: t, home: "home.html", files: map[string]string{"": "query-all.json"}}
}

func eightyAdapter(f *eightyFake) eightythousandhours {
	s := NewEightyThousandHours(f).(eightythousandhours)
	s.now = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	return s
}

func TestEightyThousandHoursMapsPostingsAndSkipsWhatIsNoJob(t *testing.T) {
	jobs, err := eightyAdapter(newEightyFake(t)).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	// Five records: the evergreen list page and the course are dropped.
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3: %+v", len(jobs), jobs)
	}
	byTitle := map[string]*Job{}
	for i := range jobs {
		byTitle[jobs[i].Title] = &jobs[i]
	}
	ats := byTitle["Operations Coordinator"]
	forms := byTitle["Evaluators, Systematic Reviews"]
	intern := byTitle["Intern, Information Technology (Spring 2027)"]
	if ats == nil || forms == nil || intern == nil {
		t.Fatalf("a posting is missing: %+v", jobs)
	}
	if ats.Company != "Longview Philanthropy" || ats.EmploymentType != "full_time" || ats.Description == "" {
		t.Errorf("ats: %q %q body=%d", ats.Company, ats.EmploymentType, len(ats.Description))
	}
	if ats.ExternalApplyURL != "https://jobs.ashbyhq.com/longview/4eb92307-25f6-44ad-b2c1-30f2f1ab92f9" || ats.ApplyMethod != ApplyExternal {
		t.Errorf("apply = %q %q, want the employer link without utm parameters", ats.ApplyMethod, ats.ExternalApplyURL)
	}
	if ats.URL != "https://jobs.80000hours.org/?jobPk="+ats.ExternalID {
		t.Errorf("url = %q", ats.URL)
	}
	if !slices.Equal(ats.Countries, []string{"gb", "us"}) {
		t.Errorf("countries = %v", ats.Countries)
	}
	if ats.ApplicationDeadline == nil || ats.ApplicationDeadline.Format("2006-01-02") != "2027-01-03" {
		t.Errorf("deadline = %v", ats.ApplicationDeadline)
	}
	// posted_at is the index's January 2022 placeholder; created_at stands in.
	if forms.PostedAt == nil || forms.PostedAt.Format("2006-01-02") != "2024-10-29" {
		t.Errorf("posted at = %v, want created_at 2024-10-29", forms.PostedAt)
	}
	if ats.PostedAt == nil || ats.PostedAt.Format("2006-01-02") != "2026-12-16" {
		t.Errorf("posted at = %v, want posted_at 2026-12-16", ats.PostedAt)
	}
	if !intern.Remote || intern.WorkMode != "remote" || intern.EmploymentType != "internship" {
		t.Errorf("intern: remote=%v mode=%q type=%q", intern.Remote, intern.WorkMode, intern.EmploymentType)
	}
}

func TestEightyThousandHoursDropsAPostingPastItsClosingDate(t *testing.T) {
	s := eightyAdapter(newEightyFake(t))
	s.now = func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) }
	jobs, err := s.Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.Title == "Intern, Information Technology (Spring 2027)" {
			t.Errorf("a posting closing on 2026-12-18 was kept on 2026-12-19")
		}
	}
}

func TestEightyThousandHoursNeedsTheKeyFromThePage(t *testing.T) {
	f := newEightyFake(t)
	c, err := eightyAdapter(f).creds(context.Background())
	if err != nil || c.app != "W6KM1UDIB3" || c.key != "testsearchkey1234" || c.index != "jobs_prod" {
		t.Errorf("creds = %+v, %v", c, err)
	}
	f.home = "" // page unreadable: no key, so the run fails rather than guess one
	if _, err := eightyAdapter(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a run with no search key reported success")
	}
}

func TestEightyThousandHoursPartitionsAnIndexPastTheCap(t *testing.T) {
	f := newEightyFake(t)
	f.files = map[string]string{
		"":                          "query-all.json",
		"tags_role_type:Full-time":  "query-full-time.json",
		"tags_role_type:Internship": "query-internship.json",
		"tags_role_type:Course":     "query-course.json",
	}
	s := eightyAdapter(f)
	s.hitsCap = 4 // the fixture index "holds" five records, more than one query pages through
	f.nbHits = 5
	jobs, err := s.Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3", len(jobs))
	}
	if len(f.queries) != 5 {
		t.Errorf("%d queries, want 1 unfiltered + 3 role-type slices + the closing count", len(f.queries))
	}
}

// A walk that cannot account for every record the index counts is a failed crawl, not a short one.
func TestEightyThousandHoursFailsWhenTheWalkFallsShortOfTheCount(t *testing.T) {
	f := newEightyFake(t)
	f.files = map[string]string{
		"":                          "query-all.json",
		"tags_role_type:Full-time":  "query-full-time.json",
		"tags_role_type:Internship": "query-internship.json",
		"tags_role_type:Course":     "query-course.json",
	}
	s := eightyAdapter(f)
	s.hitsCap = 4
	f.nbHits = 6 // one record exists that no slice returns
	if _, err := s.Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a partial walk reported success")
	}
}

func TestEightyThousandHoursFailsOnAnEmptyIndexAndOnARefusedKey(t *testing.T) {
	f := newEightyFake(t)
	f.failAll = true
	if _, err := eightyAdapter(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a refused query reported success")
	}
	f = newEightyFake(t)
	f.nbHits = 0
	f.files[""] = "query-empty.json"
	if err := os.WriteFile("testdata/eightythousandhours/query-empty.json", []byte(`{"hits":[],"nbHits":0,"nbPages":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove("testdata/eightythousandhours/query-empty.json") })
	if _, err := eightyAdapter(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("an index reporting nothing reported success")
	}
}

func TestEightyThousandHoursIsABoardlessAggregator(t *testing.T) {
	s := NewEightyThousandHours(newEightyFake(t))
	if _, ok := s.(interface{ Boardless() }); !ok {
		t.Error("not boardless")
	}
	if _, ok := s.(interface{ Aggregator() }); !ok {
		t.Error("not an aggregator")
	}
	if !isFullCatalog(s) {
		t.Error("not fullCatalog")
	}
}

// Every page of a query is requested and its hits kept: a walk that stopped at page 0 would
// return two of the five records and fail the index's own count.
func TestEightyThousandHoursReadsEveryPageOfAQuery(t *testing.T) {
	f := newEightyFake(t)
	f.files = map[string]string{"#0": "query-paged-0.json", "#1": "query-paged-1.json", "#2": "query-paged-2.json"}
	jobs, err := eightyAdapter(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	var pages []int
	for _, q := range f.queries {
		pages = append(pages, q["page"].(int))
	}
	if !slices.Equal(pages, []int{0, 1, 2, 0}) { // the last is the closing count
		t.Errorf("pages requested = %v, want [0 1 2 0]", pages)
	}
	if len(jobs) != 3 { // five records, the evergreen list and the course are not postings
		t.Errorf("got %d jobs, want 3 from pages 0-2", len(jobs))
	}
}

// A record the index lists with a missing title is a hole in the data, not a removal: it is
// yielded as an unreadable marker so the source-wide sweep leaves it open.
func TestEightyThousandHoursMarksARecordMissingItsTitleUnreadable(t *testing.T) {
	f := newEightyFake(t)
	f.files = map[string]string{"": "query-hole.json"}
	jobs, err := eightyAdapter(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	var unreadable []string
	for _, j := range jobs {
		if j.Unreadable {
			unreadable = append(unreadable, j.ExternalID)
		}
	}
	if len(jobs) != 2 || !slices.Equal(unreadable, []string{"99999"}) {
		t.Errorf("jobs=%d unreadable=%v", len(jobs), unreadable)
	}
}

// The index counts differently after the walk than before: the partitions may not be one
// consistent listing, so the run fails rather than claim the whole catalogue.
func TestEightyThousandHoursFailsWhenTheIndexChangesDuringTheWalk(t *testing.T) {
	f := newEightyFake(t)
	f.driftAfterFirst = 6
	if _, err := eightyAdapter(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a run whose index count moved during the walk reported success")
	}
}

// An expired record with a hole in it is not worth a marker: it is gone either way.
func TestEightyThousandHoursDoesNotMarkAnExpiredRecordUnreadable(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	past, future := now.Add(-48*time.Hour).Unix(), now.Add(48*time.Hour).Unix()
	for _, h := range []eightyHit{
		{ObjectID: "1", CompanyName: "Acme", ClosesAt: &past},
		{ObjectID: "2", Title: "Role", ClosesAt: &past},
	} {
		if h.unreadable(now) {
			t.Errorf("%s: an expired record was marked unreadable", h.ObjectID)
		}
	}
	for _, h := range []eightyHit{
		{ObjectID: "3", CompanyName: "Acme", ClosesAt: &future},
		{ObjectID: "4", Title: "Role"},
	} {
		if !h.unreadable(now) {
			t.Errorf("%s: an open record with a hole was not marked unreadable", h.ObjectID)
		}
	}
}
