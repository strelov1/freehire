package sources

import (
	"context"
	"slices"
	"testing"
)

// The fixtures are trimmed from live themuse.com responses fetched 2026-12-17 through the
// Scrapling http tier: the sitemap index cut to four of its 32 entries, two job sitemaps cut to a
// few URLs (one a company page, one a posting the site answers 410 for), and posting pages (one remote, one with an hourly salary) cut to
// their JobPosting block with the description shortened.

const (
	themuseIndexURL  = themuseSitemapURL
	themuseJobs0URL  = "https://www.themuse.com/sitemaps/jobs-0.xml"
	themuseJobs1URL  = "https://www.themuse.com/sitemaps/jobs-1.xml"
	themuseBrexURL   = "https://www.themuse.com/jobs/brex/enterprise-risk-analytics-senior-analyst"
	themuseHuntURL   = "https://www.themuse.com/jobs/huntress/soc-support-specialist-pacific-time-zone"
	themuseGoneURL   = "https://www.themuse.com/jobs/acme/not-a-real-posting-zz"
	themuseSpaceXURL = "https://www.themuse.com/jobs/spacex/accountant-revenue"
	themuseTwilioURL = "https://www.themuse.com/jobs/twilio/sr-manager-public-sector"
	themuseTJXURL    = "https://www.themuse.com/jobs/thetjxcompaniesinc/beauty-expert-d9d2f6"
)

func newTheMuseFake(t *testing.T) *sitemapBoardFake {
	t.Helper()
	return &sitemapBoardFake{t: t, dir: "themuse", files: map[string]string{
		themuseIndexURL:  "sitemap-index.xml",
		themuseJobs0URL:  "jobs-0.xml",
		themuseJobs1URL:  "jobs-1.xml",
		themuseBrexURL:   "posting-brex.html",
		themuseHuntURL:   "posting-huntress.html",
		themuseSpaceXURL: "posting-spacex.html",
		themuseTwilioURL: "posting-twilio.html",
		themuseTJXURL:    "posting-tjx.html",
	}}
}

func fastTheMuse(f *sitemapBoardFake) themuse {
	s := NewTheMuse(f).(themuse)
	s.limiter = noWait{}
	return s
}

func TestTheMuseMarkers(t *testing.T) {
	s := NewTheMuse(nil)
	if got := s.Provider(); got != "themuse" {
		t.Errorf("Provider() = %q, want themuse", got)
	}
	if _, ok := s.(boardless); !ok {
		t.Error("themuse should implement the boardless marker")
	}
	if _, ok := s.(aggregator); !ok {
		t.Error("themuse should implement the aggregator marker")
	}
	if !isFullCatalog(s) {
		t.Error("themuse should implement the fullCatalog marker")
	}
}

func TestTheMuseRegisteredAndFilterable(t *testing.T) {
	if _, ok := All(nil)["themuse"]; !ok {
		t.Error("All() should register provider themuse")
	}
	if !slices.Contains(FilterableProviders(), "themuse") {
		t.Error("FilterableProviders() should include themuse")
	}
}

func TestTheMuseID(t *testing.T) {
	for loc, want := range map[string]string{
		themuseBrexURL:                                           "brex/enterprise-risk-analytics-senior-analyst",
		"https://www.themuse.com/jobs/spacex":                    "",
		"https://www.themuse.com/jobs/spacex/role/apply":         "",
		"https://www.themuse.com/jobs/spacex/apply":              "",
		"https://www.themuse.com/companies/spacex/role/x":        "",
		"https://www.themuse.com/search/location/new-york-city":  "",
		"https://example.com/jobs/spacex/accountant-revenue":     "",
		"https://www.themuse.com/jobs/spacex/accountant-revenue": "spacex/accountant-revenue",
	} {
		if got := themuseID(loc); got != want {
			t.Errorf("themuseID(%q) = %q, want %q", loc, got, want)
		}
	}
}

func TestTheMuseReadsEveryJobSitemapAndMapsPostings(t *testing.T) {
	f := newTheMuseFake(t)
	jobs, err := fastTheMuse(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 5 {
		t.Fatalf("got %d jobs, want 5 (the gone page and the company page yield nothing): %+v", len(jobs), jobs)
	}
	if f.fetched("https://www.themuse.com/sitemaps/companies.xml") || f.fetched("https://www.themuse.com/sitemaps/base.xml") {
		t.Error("read a sitemap that lists no posting")
	}
	got := map[string]Job{}
	for _, j := range jobs {
		got[j.ExternalID] = j
	}
	b := got["brex/enterprise-risk-analytics-senior-analyst"]
	if b.URL != themuseBrexURL || b.Title != "Enterprise Risk Analytics Senior Analyst" || b.Company != "Brex" {
		t.Errorf("brex identity = %q / %q / %q", b.URL, b.Title, b.Company)
	}
	if b.Location != "São Paulo" || !slices.Equal(b.Countries, []string{"br"}) || b.Description == "" || b.PostedAt == nil {
		t.Errorf("brex facts = %q %v %d %v", b.Location, b.Countries, len(b.Description), b.PostedAt)
	}
	if h := got["huntress/soc-support-specialist-pacific-time-zone"]; h.Company != "Huntress" || !slices.Equal(h.Countries, []string{"us"}) {
		t.Errorf("huntress = %q %v", h.Company, h.Countries)
	}
	if tw := got["twilio/sr-manager-public-sector"]; !tw.Remote || tw.WorkMode != "remote" || !slices.Equal(tw.Countries, []string{"us"}) {
		t.Errorf("twilio remote/mode/countries = %v %q %v", tw.Remote, tw.WorkMode, tw.Countries)
	}
	if tjx := got["thetjxcompaniesinc/beauty-expert-d9d2f6"]; tjx.SalaryMin == nil || *tjx.SalaryMin != 13 || tjx.SalaryCurrency != "USD" || tjx.SalaryPeriod != "hour" {
		t.Errorf("tjx salary = %v %q %q", tjx.SalaryMin, tjx.SalaryCurrency, tjx.SalaryPeriod)
	}
	if s := got["spacex/accountant-revenue"]; s.Location != "Hawthorne" || s.Company != "SpaceX" {
		t.Errorf("spacex = %q %q", s.Location, s.Company)
	}
}

func TestTheMuseRefreshesSeenAndSpendsTheBudgetOnTheNewestFirst(t *testing.T) {
	f := newTheMuseFake(t)
	s := fastTheMuse(f)
	s.maxNew, s.freshLane = 1, 1
	jobs, err := s.FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id == "spacex/accountant-revenue" })
	if err != nil {
		t.Fatal(err)
	}
	var refreshed, read []string
	for _, j := range jobs {
		if j.SeenRefresh {
			refreshed = append(refreshed, j.ExternalID)
		} else {
			read = append(read, j.ExternalID)
		}
	}
	if !slices.Equal(refreshed, []string{"spacex/accountant-revenue"}) || f.fetched(themuseSpaceXURL) {
		t.Errorf("refreshed = %v (page fetched: %v); a stored posting is refreshed by identity", refreshed, f.fetched(themuseSpaceXURL))
	}
	if !slices.Equal(read, []string{"brex/enterprise-risk-analytics-senior-analyst"}) {
		t.Errorf("read = %v; the budget of one goes to the first unseen posting in the sitemap", read)
	}
}

func TestTheMuseFailsWhenAJobSitemapDoesNot(t *testing.T) {
	f := newTheMuseFake(t)
	delete(f.files, themuseJobs1URL)
	if _, err := fastTheMuse(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a missing job sitemap must fail the run, not shrink the catalogue")
	}
}

func TestTheMuseFailsWhenTheIndexListsNoJobSitemap(t *testing.T) {
	f := newTheMuseFake(t)
	f.files[themuseIndexURL] = "jobs-0.xml" // a urlset, not an index
	if _, err := fastTheMuse(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("an index naming no job sitemap must fail the run")
	}
}

func TestTheMuseFailsWhenAJobSitemapIsNotASitemap(t *testing.T) {
	f := newTheMuseFake(t)
	f.files[themuseJobs1URL] = "posting-spacex.html" // a 200 page, not a urlset
	if _, err := fastTheMuse(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a job sitemap answered by a page must fail the run, not read as empty")
	}
}
