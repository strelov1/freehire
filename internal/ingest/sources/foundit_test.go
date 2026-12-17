package sources

import (
	"bytes"
	"compress/gzip"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"
)

//go:embed testdata/foundit
var founditFixtures embed.FS

// founditFake serves the live fixtures (fetched 2026-11-17: trimmed sitemaps and the
// Infosys posting's JobPosting block). The active files are served gzip-compressed, as the site
// serves them; a page with no fixture answers 403 as Akamai does.
type founditFake struct {
	files   map[string]string // sitemap URL -> fixture name
	failMap map[string]error  // sitemap URL -> error
	pageErr error

	mu    sync.Mutex
	pages []string
}

const founditXMLBase = founditBase + "/xmlsitemap/"

func newFounditFake() *founditFake {
	return &founditFake{files: map[string]string{
		founditSitemapIndex:                            "index.xml",
		founditXMLBase + "active-jobs-sitemap0.xml.gz": "active0.xml",
		founditXMLBase + "active-jobs-sitemap1.xml.gz": "active1.xml",
		founditXMLBase + "todays-jobs-sitemap.xml.gz":  "today.xml",
	}}
}

func founditFixture(name string) []byte {
	raw, err := founditFixtures.ReadFile("testdata/foundit/" + name)
	if err != nil {
		panic(err)
	}
	return raw
}

func (f *founditFake) GetStream(_ context.Context, u, _ string, fn func(io.Reader) error) error {
	if err := f.failMap[u]; err != nil {
		return err
	}
	name, ok := f.files[u]
	if !ok {
		return &StatusError{Method: "GET", Code: 404, URL: u}
	}
	body := founditFixture(name)
	if strings.HasSuffix(u, ".gz") && strings.HasPrefix(name, "active") {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(body)
		_ = zw.Close()
		body = buf.Bytes()
	}
	return fn(bytes.NewReader(body))
}

func (f *founditFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.pages = append(f.pages, u)
	f.mu.Unlock()
	if f.pageErr != nil {
		return nil, f.pageErr
	}
	if u != fmt.Sprintf(founditDetailURL, 69831148) {
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	}
	return html.Parse(bytes.NewReader(founditFixture("seeker_69831148.html")))
}

func fastFoundit(f *founditFake) foundit {
	s := NewFoundit(f).(foundit)
	s.limiter = nopWaiter{}
	s.retryBackoff = time.Millisecond
	return s
}

type nopWaiter struct{}

func (nopWaiter) Wait(context.Context) error { return nil }

func TestFounditListsEverySitemapPostingNewestFirstOnce(t *testing.T) {
	postings, err := fastFoundit(newFounditFake()).list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, p := range postings {
		ids = append(ids, p.id)
	}
	// 6 distinct postings across the three files; 69802546 is in both active files and the
	// search landing page is no posting. Newest id first.
	want := []int64{69831149, 69831148, 69818763, 69802547, 69802546, 44138175}
	if fmt.Sprint(ids) != fmt.Sprint(want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
}

func TestFounditFetchReadsNewPostingsAndRefreshesSeenOnes(t *testing.T) {
	f := newFounditFake()
	jobs, err := fastFoundit(f).FetchNew(context.Background(), CompanyEntry{},
		func(id string) bool { return id != "69831148" })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.pages) != 1 || f.pages[0] != fmt.Sprintf(founditDetailURL, 69831148) {
		t.Fatalf("page reads = %v, want only the unseen posting", f.pages)
	}
	if len(jobs) != 6 {
		t.Fatalf("got %d jobs, want 6 (5 refreshed + 1 read)", len(jobs))
	}
	var read Job
	refreshed := 0
	for _, j := range jobs {
		if j.SeenRefresh {
			refreshed++
			if j.Description != "" {
				t.Errorf("a refreshed posting must carry no body: %+v", j)
			}
			continue
		}
		read = j
	}
	if refreshed != 5 {
		t.Errorf("refreshed %d, want 5", refreshed)
	}
	if read.ExternalID != "69831148" || !strings.HasPrefix(read.Title, "Product Data") || read.Company != "Bosch India" {
		t.Errorf("identity = %+v", read)
	}
	if !strings.Contains(read.Description, "bill of materials") {
		t.Errorf("Description = %q", read.Description)
	}
	if read.Location != "India" || read.EmploymentType != "full_time" {
		t.Errorf("Location/EmploymentType = %q/%q", read.Location, read.EmploymentType)
	}
	if read.PostedAt == nil || !read.PostedAt.Equal(time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("PostedAt = %v, want 2026-11-16 (day first)", read.PostedAt)
	}
	if read.SalaryMin != nil {
		t.Errorf("a hidden salary must not be published: %+v", read)
	}
	if len(read.FallbackCountries) != 1 || read.FallbackCountries[0] != "in" {
		t.Errorf("FallbackCountries = %v", read.FallbackCountries)
	}
}

func TestFounditReadsAtMostTheRunBoundNewestFirst(t *testing.T) {
	f := newFounditFake()
	s := fastFoundit(f)
	s.maxNewPerRun = 2
	jobs, err := s.FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	// The two newest ids are asked about (69831149 has no page, 69831148 has); nothing past the
	// bound is read, and the deferred postings are not yielded body-less.
	got := strings.Join(f.pages, " ")
	if len(f.pages) != 2 || !strings.Contains(got, "id=69831149") || !strings.Contains(got, "id=69831148") {
		t.Errorf("page reads = %v, want the two newest", f.pages)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "69831148" {
		t.Errorf("jobs = %+v, want only the readable one of the two", jobs)
	}
}

func TestFounditFailsWhenAnyNamedSitemapFails(t *testing.T) {
	f := newFounditFake()
	f.failMap = map[string]error{founditXMLBase + "active-jobs-sitemap1.xml.gz": errors.New("boom")}
	if _, err := fastFoundit(f).FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return true }); err == nil {
		t.Fatal("a short sitemap list must fail the crawl, not read as a shrunken catalogue")
	}
}

func TestFounditFailsWhenTheIndexNamesNoActiveFile(t *testing.T) {
	f := newFounditFake()
	f.files = map[string]string{founditSitemapIndex: "today.xml"} // a urlset where the index should be
	if _, err := fastFoundit(f).list(context.Background()); err == nil {
		t.Fatal("an index naming no active-jobs file must fail")
	}
}

// refuseThenServe refuses the first n page reads with Akamai's 403 and serves the rest, as the
// rotating proxy does when an exit is bad.
type refuseThenServe struct {
	*founditFake
	refuse int
}

func (r *refuseThenServe) GetHTML(ctx context.Context, u string) (*html.Node, error) {
	r.mu.Lock()
	refused := len(r.pages) < r.refuse
	r.mu.Unlock()
	if refused {
		r.mu.Lock()
		r.pages = append(r.pages, u)
		r.mu.Unlock()
		return nil, &StatusError{Method: "GET", Code: 403, URL: u}
	}
	return r.founditFake.GetHTML(ctx, u)
}

func TestFounditAsksAgainAfterARefusedPage(t *testing.T) {
	r := &refuseThenServe{founditFake: newFounditFake(), refuse: founditRetries}
	s := NewFoundit(r).(foundit)
	s.limiter, s.retryBackoff = nopWaiter{}, time.Millisecond
	jobs, err := s.FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id != "69831148" })
	if err != nil {
		t.Fatal(err)
	}
	var read int
	for _, j := range jobs {
		if !j.SeenRefresh {
			read++
		}
	}
	if read != 1 || len(r.pages) != founditRetries+1 {
		t.Errorf("read %d postings in %d requests, want 1 after %d refusals", read, len(r.pages), founditRetries)
	}
}

func TestFounditFailsACrawlWhosePagesAllFail(t *testing.T) {
	f := newFounditFake()
	f.pageErr = &StatusError{Method: "GET", Code: 403, URL: "x"}
	_, err := fastFoundit(f).FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err == nil || !strings.Contains(err.Error(), "none answered") {
		t.Fatalf("err = %v, want a none-answered failure", err)
	}
}

func TestFounditDropsAPostingTheSiteSaysIsGone(t *testing.T) {
	f := newFounditFake()
	f.pageErr = &StatusError{Method: "GET", Code: 404, URL: "x"}
	jobs, err := fastFoundit(f).FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("a 404 is an answer, not an outage: %v", err)
	}
	if len(jobs) != 0 {
		t.Errorf("jobs = %+v, want none", jobs)
	}
}

func TestFounditJobRefusesWhatIsNotAPosting(t *testing.T) {
	p := founditPosting{id: 1, url: founditBase + "/job/x-1"}
	good := founditLD{Title: "Dev", Description: "<p>body</p>"}
	good.HiringOrganization.Name = "Acme"
	if _, ok := founditJob(good, p); !ok {
		t.Fatal("a complete posting was refused")
	}
	for name, mut := range map[string]func(*founditLD){
		"no title":   func(l *founditLD) { l.Title = "" },
		"no company": func(l *founditLD) { l.HiringOrganization.Name = "" },
		"no body":    func(l *founditLD) { l.Description = "  " },
	} {
		l := good
		mut(&l)
		if _, ok := founditJob(l, p); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFounditPlacesReadsAPlaceOrAList(t *testing.T) {
	one := `{"address":{"addressLocality":"Pune, Maharashtra, India"}}`
	two := `[{"address":{"addressLocality":"Pune, Maharashtra, India"}},{"address":{"addressLocality":"Noida, Uttar Pradesh, India"}},{"address":{"addressLocality":"Pune, Maharashtra, India"}}]`
	if got := founditPlaces([]byte(one)); got != "Pune, Maharashtra, India" {
		t.Errorf("one = %q", got)
	}
	if got := founditPlaces([]byte(two)); got != "Pune, Maharashtra, India; Noida, Uttar Pradesh, India" {
		t.Errorf("two = %q", got)
	}
	if got := founditPlaces(nil); got != "" {
		t.Errorf("none = %q", got)
	}
}

func TestFounditJobMapsAYearlySalaryAndRemote(t *testing.T) {
	p := founditPosting{id: 1, url: founditBase + "/job/x-1"}
	ld := founditLD{Title: "Dev", Description: "<p>body</p>", JobLocationType: "TELECOMMUTE", EmploymentType: "Contract"}
	ld.HiringOrganization.Name = "Acme"
	ld.BaseSalary.Currency = "inr"
	ld.BaseSalary.Value.UnitText = "YEAR"
	ld.BaseSalary.Value.MinValue, ld.BaseSalary.Value.MaxValue = 1200000, 1800000
	j, ok := founditJob(ld, p)
	if !ok || j.WorkMode != "remote" || !j.Remote || j.EmploymentType != "contract" {
		t.Errorf("job = %+v", j)
	}
	if j.SalaryMin == nil || *j.SalaryMin != 1200000 || *j.SalaryMax != 1800000 || j.SalaryCurrency != "INR" || j.SalaryPeriod != "year" {
		t.Errorf("salary = %+v", j)
	}
}

func TestFounditParsePostingIgnoresLandingPages(t *testing.T) {
	for _, u := range []string{founditBase + "/search/jobs-in-pune", founditBase + "/job/", founditBase + "/job/no-id-here", founditBase + "/srp/results?query=x"} {
		if _, ok := founditParsePosting(u); ok {
			t.Errorf("%s was read as a posting", u)
		}
	}
	if p, ok := founditParsePosting(founditBase + "/job/billing-engineer-g-r-infraprojects-limited-india-69802546"); !ok || p.id != 69802546 {
		t.Errorf("posting = %+v, %v", p, ok)
	}
}

func TestFounditIsARegisteredBoardlessAggregator(t *testing.T) {
	s, ok := All(NewClient())["foundit"]
	if !ok {
		t.Fatal("foundit is not in sources.All")
	}
	if _, ok := s.(boardless); !ok {
		t.Error("foundit should be boardless")
	}
	if _, ok := s.(aggregator); !ok {
		t.Error("foundit should be an aggregator")
	}
	if g, ok := s.(interface{ SweepGrace() time.Duration }); !ok || g.SweepGrace() != founditSweepGrace {
		t.Error("foundit should declare its sweep grace")
	}
}

// founditgulf.com fixtures: trimmed from the live sitemaps and the seeker page of an Abu Dhabi
// posting, read through the Scrapling tier on 2026-12-17.
//
//go:embed testdata/founditgulf
var founditGulfFixtures embed.FS

type founditGulfFake struct {
	pages []string
}

const founditGulfXMLBase = "https://www.founditgulf.com/xmlsitemap/"

func (f *founditGulfFake) GetStream(_ context.Context, u, _ string, fn func(io.Reader) error) error {
	names := map[string]string{
		founditGulfXMLBase + "sitemap-index.xml":           "index.xml",
		founditGulfXMLBase + "active-jobs-sitemap0.xml.gz": "active0.xml",
		founditGulfXMLBase + "active-jobs-sitemap1.xml.gz": "active1.xml",
		founditGulfXMLBase + "todays-jobs-sitemap.xml.gz":  "today.xml",
	}
	name, ok := names[u]
	if !ok {
		return &StatusError{Method: "GET", Code: 404, URL: u}
	}
	body, err := founditGulfFixtures.ReadFile("testdata/founditgulf/" + name)
	if err != nil {
		panic(err)
	}
	if strings.HasPrefix(name, "active") {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(body)
		_ = zw.Close()
		body = buf.Bytes()
	}
	return fn(bytes.NewReader(body))
}

func (f *founditGulfFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.pages = append(f.pages, u)
	if u != "https://www.founditgulf.com/seeker/job-details?id=70085676" {
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	}
	body, err := founditGulfFixtures.ReadFile("testdata/founditgulf/seeker_70085676.html")
	if err != nil {
		panic(err)
	}
	return html.Parse(bytes.NewReader(body))
}

func fastFounditGulf(f *founditGulfFake) foundit {
	s := NewFounditGulf(f).(foundit)
	s.limiter = nopWaiter{}
	s.retryBackoff = time.Millisecond
	return s
}

func TestFounditGulfReadsItsOwnHostAndTakesTheCountryFromTheSlug(t *testing.T) {
	f := &founditGulfFake{}
	s := fastFounditGulf(f)
	if s.Provider() != "founditgulf" {
		t.Fatalf("provider = %q", s.Provider())
	}
	postings, err := s.list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, p := range postings {
		got[p.id] = p.country
	}
	// 70133154 ends in "gulf", which names no country; 69868036 is listed in both active files.
	want := map[int64]string{70132637: "kw", 70133154: "", 70154774: "qa", 70162626: "sa", 70085676: "ae", 69868036: "ae", 69856136: "eg"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("countries = %v, want %v", got, want)
	}
	jobs, err := s.FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id != "70085676" })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.pages) != 1 || f.pages[0] != "https://www.founditgulf.com/seeker/job-details?id=70085676" {
		t.Fatalf("page reads = %v", f.pages)
	}
	var read Job
	for _, j := range jobs {
		if !j.SeenRefresh {
			read = j
		}
	}
	if read.ExternalID != "70085676" || read.Location != "Abu Dhabi" || read.Company == "" || read.Description == "" {
		t.Errorf("job = %+v", read)
	}
	if strings.Join(read.FallbackCountries, ",") != "ae" || !strings.HasPrefix(read.URL, "https://www.founditgulf.com/job/") {
		t.Errorf("country/url = %v %q", read.FallbackCountries, read.URL)
	}
}

func TestFounditGulfCountryFromTheSlugTail(t *testing.T) {
	for slug, want := range map[string]string{
		"cook-acme-ras-al-khaimah-1":       "ae",
		"cook-acme-kuwait-city-2":          "kw",
		"cook-acme-united-arab-emirates-3": "ae",
		"cook-acme-khamis-mushait-4":       "sa",
		"cook-acme-port-said-5":            "eg",
		"cook-alshaya-group-gulf-6":        "",
		"cook-acme-city-7":                 "",
		"dubai-8":                          "ae",
	} {
		if got := founditGulfCountry("https://www.founditgulf.com/job/" + slug); got != want {
			t.Errorf("%s = %q, want %q", slug, got, want)
		}
	}
}

func TestFounditGulfIsRegisteredBoardlessAggregatorOnTheScraplingTier(t *testing.T) {
	s, ok := All(NewClient())["founditgulf"]
	if !ok {
		t.Fatal("founditgulf is not in sources.All")
	}
	if _, ok := s.(boardless); !ok {
		t.Error("founditgulf should be boardless")
	}
	if _, ok := s.(aggregator); !ok {
		t.Error("founditgulf should be an aggregator")
	}
	if g, ok := s.(interface{ SweepGrace() time.Duration }); !ok || g.SweepGrace() != founditSweepGrace {
		t.Error("founditgulf should declare its sweep grace")
	}
}
