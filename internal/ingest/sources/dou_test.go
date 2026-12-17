package sources

import (
	"context"
	"encoding/xml"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// The fixtures are trimmed from live jobs.dou.ua responses fetched 2026-12-17 through the
// Scrapling http tier with the proxy: the listing cut to its category filter's first options,
// the Python feed cut to three items (descriptions shortened), and one posting page cut to its
// employer block, title, place, salary and the first sections of its body.

const (
	douKrabURL    = "https://jobs.dou.ua/companies/tov-krab-tech/vacancies/383077/"
	douGoneURL    = "https://jobs.dou.ua/companies/6037/vacancies/379518/"
	douFlakyURL   = "https://jobs.dou.ua/companies/a-listware/vacancies/383057/"
	douPythonFeed = douFeedURL + "Python"
)

// douFake serves fixtures by URL: a missing key answers 404 (a gone page), a key in refuse 503.
type douFake struct {
	t      *testing.T
	files  map[string]string
	refuse map[string]bool
	mu     sync.Mutex
	got    []string
}

func (f *douFake) read(u string) ([]byte, error) {
	f.mu.Lock()
	f.got = append(f.got, u)
	f.mu.Unlock()
	if f.refuse[u] {
		return nil, &StatusError{Method: "GET", Code: 503, URL: u}
	}
	name, ok := f.files[u]
	if !ok {
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	}
	b, err := os.ReadFile("testdata/dou/" + name) //nolint:gosec // Fixture path chosen by the test.
	if err != nil {
		f.t.Fatal(err)
	}
	return b, nil
}

func (f *douFake) GetXML(_ context.Context, u string, v any) error {
	b, err := f.read(u)
	if err != nil {
		return err
	}
	return xml.Unmarshal(b, v)
}

func (f *douFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	b, err := f.read(u)
	if err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(string(b)))
}

func (f *douFake) fetched(u string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.got, u)
}

func newDOUFake(t *testing.T) *douFake {
	t.Helper()
	return &douFake{t: t, refuse: map[string]bool{douFlakyURL: true, douFeedURL + "AI%2FML": true}, files: map[string]string{
		douListURL:           "listing.html",
		douPythonFeed:        "feed-python.xml",
		douFeedURL + "Sales": "feed-python.xml", // the same postings under a second category
		douFeedURL + "%D0%92%D1%96%D0%B9%D1%81%D1%8C%D0%BA%D0%BE%D0%B2%D0%B0+%D1%81%D0%BF%D1%80%D0%B0%D0%B2%D0%B0": "feed-empty.xml",
		douKrabURL: "posting-krab.html",
	}}
}

func newTestDOU(f *douFake) dou {
	return dou{http: f, limiter: noWait{}, maxNewPerRun: douMaxNewPerRun, deadlineMargin: douDeadlineMargin}
}

func TestDOUMarkers(t *testing.T) {
	s := NewDOU(nil)
	if s.Provider() != "dou" {
		t.Errorf("Provider() = %q", s.Provider())
	}
	if _, ok := s.(boardless); !ok {
		t.Error("dou should be boardless")
	}
	if _, ok := s.(aggregator); !ok {
		t.Error("dou should be an aggregator")
	}
	if g := s.(dou).SweepGrace(); g != douSweepGrace {
		t.Errorf("SweepGrace() = %v", g)
	}
	if _, ok := All(nil)["dou"]; !ok {
		t.Error("All() should register provider dou")
	}
}

func TestDOUPosting(t *testing.T) {
	id, u := douPosting("https://jobs.dou.ua/companies/tov-krab-tech/vacancies/383077/?utm_source=jobsrss")
	if id != "383077" || u != douKrabURL {
		t.Errorf("douPosting = %q, %q", id, u)
	}
	for _, link := range []string{"", "https://jobs.dou.ua/vacancies/?category=Python", "https://jobs.dou.ua/companies/x/", "https://example.com/companies/x/vacancies/1/"} {
		if id, _ := douPosting(link); id != "" {
			t.Errorf("douPosting(%q) = %q, want none", link, id)
		}
	}
}

func TestDOUReadsFeedsHydratesNewAndSkipsGoneAndUnreadablePages(t *testing.T) {
	f := newDOUFake(t)
	jobs, err := newTestDOU(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1 (a gone page and an unreadable one yield nothing): %+v", len(jobs), jobs)
	}
	j := jobs[0]
	if j.ExternalID != "383077" || j.URL != douKrabURL {
		t.Errorf("identity = %q %q", j.ExternalID, j.URL)
	}
	if j.Title != "Python Developer (Middle)" || j.Company != "ТОВ Краб-Тех" || j.Location != "Харків" {
		t.Errorf("title/company/location = %q / %q / %q", j.Title, j.Company, j.Location)
	}
	if !slices.Equal(j.Countries, []string{"ua"}) || j.Remote || j.WorkMode != "" || !j.IsTechHint {
		t.Errorf("countries/remote/mode/tech = %v %v %q %v", j.Countries, j.Remote, j.WorkMode, j.IsTechHint)
	}
	if j.SalaryMin == nil || *j.SalaryMin != 1500 || *j.SalaryMax != 3000 || j.SalaryCurrency != "USD" || j.SalaryPeriod != "month" {
		t.Errorf("salary = %v-%v %s %s", j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
	}
	if want := time.Date(2026, 12, 16, 15, 1, 42, 0, time.UTC); j.PostedAt == nil || !j.PostedAt.Equal(want) {
		t.Errorf("posted = %v, want %v", j.PostedAt, want)
	}
	for _, want := range []string{"<h3>Responsibilities</h3>", "<li>", "Python"} {
		if !strings.Contains(j.Description, want) {
			t.Errorf("description lacks %q: %.200q", want, j.Description)
		}
	}
	if !f.fetched(douFeedURL + "AI%2FML") {
		t.Error("the AI/ML feed (which fails in this fake) was not tried; a failing category must not stop the others")
	}
}

func TestDOURefreshesAStoredPostingWithoutBuyingItsPage(t *testing.T) {
	f := newDOUFake(t)
	jobs, err := newTestDOU(f).FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id == "383077" })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || !jobs[0].SeenRefresh || jobs[0].ExternalID != "383077" {
		t.Fatalf("jobs = %+v, want one refresh of 383077", jobs)
	}
	if f.fetched(douKrabURL) {
		t.Error("a stored posting's page was requested")
	}
}

func TestDOUFailsWhenEveryFeedFailsOrTheListingNamesNoCategory(t *testing.T) {
	f := newDOUFake(t)
	f.files = map[string]string{douListURL: "listing.html"} // every feed 404s
	if _, err := newTestDOU(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("every category feed failing must fail the crawl")
	}
	f = newDOUFake(t)
	f.files[douListURL] = "feed-empty.xml" // no category filter on the page
	if _, err := newTestDOU(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a listing with no category must fail the crawl")
	}
	f = newDOUFake(t)
	f.files[douPythonFeed], f.files[douFeedURL+"Sales"] = "feed-empty.xml", "feed-empty.xml"
	if _, err := newTestDOU(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("feeds naming no posting must fail the crawl")
	}
}

func TestDOUPlace(t *testing.T) {
	cases := []struct {
		place     string
		remote    bool
		mode      string
		countries []string
		fallback  []string
	}{
		{"Харків", false, "", []string{"ua"}, nil},
		{"віддалено", true, "remote", nil, []string{"ua"}},
		{"Київ, Львів, Івано-Франківськ, Полтава, віддалено", true, "", []string{"ua"}, nil},
		{"Варшава (Польща)", false, "", []string{"pl"}, nil},
		{"Прага (Чехія), Варшава (Польща), віддалено", true, "", []string{"cz", "pl"}, nil},
		{"за кордоном, віддалено", true, "remote", nil, nil},
		{"Київ, за кордоном, віддалено", true, "", []string{"ua"}, nil},
		{"Лімасол (Атлантида)", false, "", nil, []string{"ua"}},
	}
	for _, c := range cases {
		p := douPage{place: c.place}
		douPlace(&p)
		if p.remote != c.remote || p.workMode != c.mode || !slices.Equal(p.countries, c.countries) || !slices.Equal(p.fallbackCountries, c.fallback) {
			t.Errorf("douPlace(%q) = remote %v mode %q countries %v fallback %v", c.place, p.remote, p.workMode, p.countries, p.fallbackCountries)
		}
	}
}

func TestDOUSalary(t *testing.T) {
	cases := []struct {
		text     string
		lo, hi   int
		currency string
	}{
		{"$1500–3000", 1500, 3000, "USD"},
		{"від $6000", 6000, 0, "USD"},
		{"до $2 500", 0, 2500, "USD"},
		{"$3000", 3000, 3000, "USD"},
		{"€1 800–2 400", 1800, 2400, "EUR"},
		{"", 0, 0, ""},
		{"за домовленістю", 0, 0, ""},
	}
	for _, c := range cases {
		lo, hi, cur := douSalary(c.text)
		got := [2]int{}
		if lo != nil {
			got[0] = *lo
		}
		if hi != nil {
			got[1] = *hi
		}
		if got != [2]int{c.lo, c.hi} || cur != c.currency {
			t.Errorf("douSalary(%q) = %v %q, want %d-%d %q", c.text, got, cur, c.lo, c.hi, c.currency)
		}
	}
}
