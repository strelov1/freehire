package sources

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/html"
)

// The fixtures are trimmed from live responses fetched 2026-12-17: listing pages cut to a few
// tiles (and the stated total), one posting page cut to its JobPosting block with the body
// shortened. michaelpage.com.au /jobs?page=0 carried 576 postings in 30-tile pages; page 103 of
// michaelpage.co.jp answered 404 past its end.

const (
	mpAU       = "https://www.michaelpage.com.au"
	mpHRURL    = mpAU + "/job-detail/principal-hr-shared-services/ref/jn-122026-7156420"
	mpTrainer  = mpAU + "/job-detail/trainer/ref/jn-062026-7048278"
	mpListing0 = mpAU + "/jobs?page=0"
	mpListing1 = mpAU + "/jobs?page=1"
)

type mpFake struct {
	t     *testing.T
	pages map[string]string // URL -> body
	codes map[string]int    // URL -> status for a failing request
	mu    sync.Mutex
	got   []string
}

func (f *mpFake) fixture(name string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "michaelpage", name)) //nolint:gosec // fixed fixture directory
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f *mpFake) GetHTML(_ context.Context, url string) (*html.Node, error) {
	f.mu.Lock()
	f.got = append(f.got, url)
	f.mu.Unlock()
	if code, ok := f.codes[url]; ok {
		return nil, &StatusError{Method: "GET", Code: code, URL: url}
	}
	body, ok := f.pages[url]
	if !ok {
		return nil, &StatusError{Method: "GET", Code: http.StatusNotFound, URL: url}
	}
	return html.Parse(strings.NewReader(body))
}

func (f *mpFake) fetched(url string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.got, url)
}

// newMPFake serves the AU fixture as a board of three postings (its stated total set to match)
// with one posting page, the HR one.
func newMPFake(t *testing.T) *mpFake {
	t.Helper()
	f := &mpFake{t: t, codes: map[string]int{}}
	f.pages = map[string]string{
		mpListing0: strings.Replace(f.fixture("listing-au.html"), "<span>576</span>", "<span>3</span>", 1),
		mpHRURL:    f.fixture("detail-au.html"),
	}
	return f
}

func newMichaelPage(f *mpFake) michaelpage {
	return michaelpage{http: f, maxNewPerRun: 100, maxPages: 50}
}

func TestMichaelPageReadsTheListingAndHydratesNewPostings(t *testing.T) {
	f := newMPFake(t)
	// The trainer and sales posting pages are not served: the site answers 404 for them.
	jobs, err := newMichaelPage(f).Fetch(context.Background(), CompanyEntry{Board: "michaelpage.com.au"})
	if err != nil {
		t.Fatal(err)
	}
	by := jobsByID(jobs)
	if len(jobs) != 1 || by["7156420"].Title == "" {
		t.Fatalf("want only the readable posting, got %+v", jobs)
	}
	j := by["7156420"]
	if j.URL != mpHRURL || j.Title != "Principal - HR Shared Services" || j.Company != "Michael Page" {
		t.Errorf("identity = %q / %q / %q", j.URL, j.Title, j.Company)
	}
	if !strings.Contains(j.Description, "Kainantu Gold Mine") {
		t.Errorf("description = %q", j.Description)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-12-01" || j.EmploymentType != "full_time" {
		t.Errorf("posted/type = %v / %q", j.PostedAt, j.EmploymentType)
	}
	if !slices.Equal(j.Countries, []string{"au"}) || j.Location != "Brisbane" {
		t.Errorf("place = %v / %q", j.Countries, j.Location)
	}
}

func TestMichaelPageRefreshesStoredPostingsWithoutAPageRead(t *testing.T) {
	f := newMPFake(t)
	seen := func(id string) bool { return id == "7048278" || id == "7138213" }
	jobs, err := newMichaelPage(f).FetchNew(context.Background(), CompanyEntry{Board: "www.michaelpage.com.au"}, seen)
	if err != nil {
		t.Fatal(err)
	}
	by := jobsByID(jobs)
	if len(jobs) != 3 || !by["7048278"].SeenRefresh || !by["7138213"].SeenRefresh || by["7156420"].SeenRefresh {
		t.Fatalf("jobs = %+v", jobs)
	}
	if f.fetched(mpTrainer) {
		t.Error("a stored posting's page was read")
	}
	// The tile alone gives the stored posting its salary and place.
	trainer := by["7048278"]
	if trainer.Title != "Trainer" || trainer.SalaryPeriod != "year" || trainer.SalaryCurrency != "AUD" || trainer.SalaryMin == nil {
		t.Errorf("trainer tile = %+v", trainer)
	}
}

func TestMichaelPageEndsAtThePastTheEndPage(t *testing.T) {
	f := newMPFake(t)
	if _, err := newMichaelPage(f).Fetch(context.Background(), CompanyEntry{Board: "michaelpage.com.au"}); err != nil {
		t.Fatal(err)
	}
	if !f.fetched(mpListing1) {
		t.Error("the walk stopped before the page that proves the end")
	}
}

func TestMichaelPageFailsAShortWalk(t *testing.T) {
	f := newMPFake(t)
	f.pages[mpListing0] = f.fixture("listing-au.html") // states 576, carries 3
	if _, err := newMichaelPage(f).Fetch(context.Background(), CompanyEntry{Board: "michaelpage.com.au"}); err == nil {
		t.Fatal("a walk that read 3 of 576 postings must not report success")
	}
}

func TestMichaelPageFailsWhenALaterPageFails(t *testing.T) {
	f := newMPFake(t)
	f.pages[mpListing0] = strings.Replace(f.fixture("listing-au.html"), "<span>576</span>", "<span>33</span>", 1)
	f.codes[mpListing1] = http.StatusServiceUnavailable
	if _, err := newMichaelPage(f).Fetch(context.Background(), CompanyEntry{Board: "michaelpage.com.au"}); err == nil {
		t.Fatal("a later listing page failing must fail the board, which is swept by what the walk saw")
	}
}

func TestMichaelPageFailsWhenTheFirstPageIsInMaintenance(t *testing.T) {
	f := newMPFake(t)
	f.codes[mpListing0] = http.StatusServiceUnavailable
	if _, err := newMichaelPage(f).Fetch(context.Background(), CompanyEntry{Board: "michaelpage.com.au"}); err == nil {
		t.Fatal("a site in maintenance mode must fail the board")
	}
}

func TestMichaelPageFailsAtThePageCeiling(t *testing.T) {
	f := newMPFake(t)
	for i := 0; i < 5; i++ {
		f.pages[fmt.Sprintf("%s/jobs?page=%d", mpAU, i)] = f.pages[mpListing0]
	}
	s := newMichaelPage(f)
	s.maxPages = 3
	if _, err := s.Fetch(context.Background(), CompanyEntry{Board: "michaelpage.com.au"}); err == nil {
		t.Fatal("a walk that hit the ceiling before the end must fail")
	}
}

func TestMichaelPageFailsWhenEveryPostingPageIsUnreadable(t *testing.T) {
	f := newMPFake(t)
	f.codes[mpHRURL] = http.StatusServiceUnavailable
	f.codes[mpTrainer] = http.StatusServiceUnavailable
	f.codes[mpAU+"/job-detail/sales-order-coordinator/ref/jn-102026-7138213"] = http.StatusServiceUnavailable
	if _, err := newMichaelPage(f).Fetch(context.Background(), CompanyEntry{Board: "michaelpage.com.au"}); err == nil {
		t.Fatal("requested posting pages that none answered must fail the crawl")
	}
}

func TestMichaelPageValidateBoard(t *testing.T) {
	s := michaelpage{}
	for _, ok := range []string{"michaelpage.com.au", "www.michaelpage.co.jp", "MichaelPage.ca"} {
		if err := s.ValidateBoard(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "example.com", "michaelpage.com.xx", "https://www.michaelpage.com.au/jobs"} {
		if err := s.ValidateBoard(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestMichaelPageSalary(t *testing.T) {
	type want struct {
		lo, hi int
		cur    string
		period string
	}
	for in, w := range map[string]want{
		"AU$115,000 - AU$120,000 per year":                                            {115000, 120000, "AUD", "year"},
		"SG$7,000 - SG$9,000 per month (SG$84,000 - SG$108,000 per year)":             {84000, 108000, "SGD", "year"},
		"MXN25,000 - MXN28,000 por mes (MXN300,000 - MXN336,000 per year)":            {300000, 336000, "MXN", "year"},
		"R$15,000 - R$15,000 por mês (R$180,000 per year)":                            {180000, 180000, "BRL", "year"},
		"COP4,000,000 - COP4,400,000 por mes (COP48,000,000 - COP52,800,000 por año)": {48000000, 52800000, "COP", "year"},
		"NTD2,500,000 - NTD3,000,000 per year":                                        {2500000, 3000000, "TWD", "year"},
		"年収 700万円 - 1000万円":                                                           {7000000, 10000000, "JPY", "year"},
		"USD40 - USD50 per hour":                                                      {40, 50, "USD", "hour"},
	} {
		lo, hi, cur, period := michaelpageSalary(in)
		if lo == nil || hi == nil || *lo != w.lo || *hi != w.hi || cur != w.cur || period != w.period {
			t.Errorf("%q = %v %v %q %q, want %+v", in, lo, hi, cur, period, w)
		}
	}
	for _, none := range []string{"", "Competitive", "Up to 10% bonus", "$100,000 per year", "100,000 per year"} {
		if _, _, cur, period := michaelpageSalary(none); cur != "" || period != "" {
			t.Errorf("%q read as %q %q", none, cur, period)
		}
	}
}

func TestMichaelPageTilesOfOtherSitesCarryTheirSalary(t *testing.T) {
	f := newMPFake(t)
	for host, c := range map[string]struct {
		file, cur string
		min       int
	}{"www.michaelpage.com.sg": {"listing-sg.html", "SGD", 84000}, "www.michaelpage.co.jp": {"listing-jp.html", "JPY", 0}} {
		root, err := f.GetHTMLString(f.fixture(c.file))
		if err != nil {
			t.Fatal(err)
		}
		tiles := michaelpageTiles(root, "https://"+host)
		if len(tiles) != 1 {
			t.Fatalf("%s: %d tiles", host, len(tiles))
		}
		j := michaelpageBaseJob(tiles[0], "xx")
		if j.SalaryCurrency != c.cur || j.SalaryPeriod != "year" || j.Title == "" || j.Location == "" || j.ExternalID == "" {
			t.Errorf("%s: %+v", host, j)
		}
		if c.min != 0 && (j.SalaryMin == nil || *j.SalaryMin != c.min) {
			t.Errorf("%s salary min = %v, want %d", host, j.SalaryMin, c.min)
		}
	}
}

// GetHTMLString parses a body the way GetHTML would.
func (*mpFake) GetHTMLString(body string) (*html.Node, error) {
	return html.Parse(strings.NewReader(body))
}
