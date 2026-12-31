package sources

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// jobsczFixtures holds pages fetched from www.jobs.cz on 2026-11-22, trimmed to a few postings:
// a listing page (a partner card, a card with pay and home-office tags, a bare card) and three
// posting pages (a general one, an IT one and the shell of a partner career site).
//
//go:embed testdata/jobscz
var jobsczFixtures embed.FS

func jobsczFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := jobsczFixtures.ReadFile("testdata/jobscz/" + name)
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return string(b)
}

// jobsczFake serves pages by URL; a URL it does not know answers 404. gets records every URL
// asked and the cookie it carried.
type jobsczFake struct {
	pages map[string]string
	errs  map[string]error

	mu      sync.Mutex
	gets    []string
	cookies []string
}

func (f *jobsczFake) GetTextWithHeaders(_ context.Context, u string, headers map[string]string) (string, error) {
	f.mu.Lock()
	f.gets = append(f.gets, u)
	f.cookies = append(f.cookies, headers["Cookie"])
	f.mu.Unlock()
	if err := f.errs[u]; err != nil {
		return "", err
	}
	if p, ok := f.pages[u]; ok {
		return p, nil
	}
	return "", &StatusError{Code: http.StatusNotFound}
}

func (f *jobsczFake) asked(sub string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, u := range f.gets {
		if strings.Contains(u, sub) {
			n++
		}
	}
	return n
}

const (
	// What a search with no posting, with a single one, and with an unknown filter shows (2026-12-27).
	jobsczEmptyListing = `<div>Nenašli jsme <strong><span class="text--warning">žádné nabídky</span></strong> práce odpovídající zadání</div>`
	jobsczOneListing   = `<p>Našli jsme pouze <strong>jednu</strong> nabídku</p><article data-jobad-id="2001535953"></article>`
	jobsczSearchForm   = `<html><body><form action="/prace/"></form></body></html>`
	// The ids of the three cards in testdata/jobscz/listing.html.
	jobsczPartnerID = "2000215518"
	jobsczOwnID     = "2001522931"
	jobsczBareID    = "2001535953"
)

// jobsczListing is the fixture's listing page, its three cards, stating total as the count.
func jobsczListing(t *testing.T, total string) string {
	t.Helper()
	return strings.Replace(jobsczFixture(t, "listing.html"), "14\u00a0971", total, 1)
}

// jobsczWorld is a site whose only populated field is the first IT one, listing the fixture page
// as a field of three postings.
func jobsczWorld(t *testing.T) *jobsczFake {
	t.Helper()
	pages := map[string]string{
		jobsczQuery("", jobsczITFields[0], 1): jobsczListing(t, "3"),
		jobsczQuery("", "", 2):                jobsczListing(t, "3"),
		jobsczPostingURL(jobsczOwnID):         jobsczFixture(t, "detail_own.html"),
	}
	for _, f := range jobsczFields {
		if q := jobsczQuery("", f, 1); pages[q] == "" {
			pages[q] = jobsczEmptyListing
		}
	}
	return &jobsczFake{pages: pages, errs: map[string]error{jobsczPostingURL(jobsczBareID): errJobsCzPartner}}
}

func TestJobsCzListingCards(t *testing.T) {
	page := jobsczFixture(t, "listing.html")
	for listing, want := range map[string]int{page: 14971, jobsczOneListing: 1, jobsczEmptyListing: 0} {
		if n, ok := jobsczTotal(listing); !ok || n != want {
			t.Errorf("total = %d, %v; want %d, true", n, ok, want)
		}
	}
	if n, ok := jobsczTotal(jobsczSearchForm); ok {
		t.Errorf("the search form states %d postings", n)
	}
	cards := jobsczCards(page)
	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3", len(cards))
	}
	if !cards[0].Partner || cards[0].ID != jobsczPartnerID || cards[0].Company != "Partner T-Mobile Czech Republic a.s." || cards[0].Location != "Liberec" {
		t.Errorf("partner card = %+v", cards[0])
	}
	own := cards[1]
	if own.Partner || own.ID != jobsczOwnID || own.Title != "Marketér s analytickou hlavou pro celý marketing Werelda" ||
		own.Company != "Wereldo.com, s.r.o." || own.Location != "Brno – Medlánky" ||
		len(own.Tags) != 1 || own.Tags[0] != "Možnost občasné práce z domova" {
		t.Errorf("own card = %+v", own)
	}
	if cards[2].Partner || len(cards[2].Tags) != 0 {
		t.Errorf("bare card = %+v", cards[2])
	}
}

func TestJobsCzDetailToJob(t *testing.T) {
	d, ok := jobsczParseDetail(jobsczFixture(t, "detail_own.html"))
	if !ok {
		t.Fatal("the posting page was not read")
	}
	card := jobsczItem{ID: jobsczOwnID, Location: "Brno – Medlánky", Tags: []string{"Možnost občasné práce z domova"}}
	job, ok := d.toJob(card)
	if !ok {
		t.Fatal("no job")
	}
	if job.Title != "Marketér s analytickou hlavou pro celý marketing Werelda" || job.Company != "Wereldo.com, s.r.o." ||
		job.URL != "https://www.jobs.cz/rpd/2001522931/" || job.Location != "Brno – Medlánky" {
		t.Errorf("job = %+v", job)
	}
	if !strings.Contains(job.Description, "Co bude tvůj cíl?") || strings.Contains(job.Description, "Odpovědět") {
		t.Errorf("description is not the body alone: %.200s", job.Description)
	}
	if job.SalaryMin == nil || *job.SalaryMin != 50000 || *job.SalaryMax != 85000 || job.SalaryCurrency != "CZK" || job.SalaryPeriod != "month" {
		t.Errorf("salary = %v-%v %s/%s", job.SalaryMin, job.SalaryMax, job.SalaryCurrency, job.SalaryPeriod)
	}
	if job.WorkMode != "hybrid" || job.Remote {
		t.Errorf("work mode = %q remote %v", job.WorkMode, job.Remote)
	}
	if job.EmploymentType != "" {
		t.Errorf("a posting stating full and part time got %q", job.EmploymentType)
	}
	if job.IsTechHint {
		t.Error("a Marketing posting is hinted technical")
	}
	if len(job.FallbackCountries) != 1 || job.FallbackCountries[0] != "cz" {
		t.Errorf("fallback countries = %v", job.FallbackCountries)
	}
}

func TestJobsCzITFieldIsHinted(t *testing.T) {
	d, ok := jobsczParseDetail(jobsczFixture(t, "detail_it.html"))
	if !ok {
		t.Fatal("the posting page was not read")
	}
	job, ok := d.toJob(jobsczItem{ID: "2001445127"})
	if !ok {
		t.Fatal("no job")
	}
	if !job.IsTechHint {
		t.Error("a posting filed under an IS/IT field is not hinted technical")
	}
	if job.EmploymentType != "full_time" {
		t.Errorf("employment type = %q, want full_time", job.EmploymentType)
	}
	if job.Location == "" {
		t.Error("the page's address is not the fallback location")
	}
}

func TestJobsCzPartnerShellIsNotAPosting(t *testing.T) {
	if _, ok := jobsczParseDetail(jobsczFixture(t, "detail_partner.html")); ok {
		t.Error("the partner shell was read as a posting")
	}
}

func TestJobsCzFetchNew(t *testing.T) {
	f := jobsczWorld(t)
	seen := func(id string) bool { return id == jobsczBareID }
	jobs, err := jobscz{http: f}.FetchNew(context.Background(), CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	byID := jobsByID(jobs)
	if len(byID) != 3 {
		t.Fatalf("jobs = %d (%v), want the new posting, the seen one and the partner's marker", len(byID), byID)
	}
	if j := byID[jobsczPartnerID]; !j.Deferred || j.URL != jobsczPostingURL(jobsczPartnerID) {
		t.Errorf("the partner's posting is not passed on by identity: %+v", j)
	}
	if j := byID[jobsczOwnID]; j.Description == "" || j.SeenRefresh {
		t.Errorf("the new posting was not hydrated: %+v", j)
	}
	if j := byID[jobsczBareID]; !j.SeenRefresh || j.Description != "" || j.Title == "" {
		t.Errorf("the seen posting is not a liveness refresh: %+v", j)
	}
	if f.asked("/rpd/"+jobsczPartnerID) != 0 {
		t.Error("a partner card cost a request")
	}
	if f.asked("/rpd/"+jobsczBareID) != 0 {
		t.Error("a seen posting cost a request")
	}
	for i, c := range f.cookies {
		if c != jobsczHeaders["Cookie"] {
			t.Fatalf("request %s carried cookie %q", f.gets[i], c)
		}
	}
}

func TestJobsCzRedirectKeepsRequestsOnTheMeasuredHost(t *testing.T) {
	ctx := context.Background()
	posting, err := http.NewRequestWithContext(ctx, http.MethodGet, jobsczPostingURL(jobsczBareID), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target string
		want   error
	}{
		{"https://t-mobile.jobs.cz/pd/" + jobsczBareID + "/", errJobsCzPartner},
		{"https://t-mobile.jobs.cz/pd/" + jobsczOwnID + "/", http.ErrUseLastResponse},
		{"https://www.jobs.cz/fp/firma-a-s-1318325/" + jobsczBareID + "/?searchId=", nil},
		{"https://www.jobs.cz/fp/firma-a-s-1318325/" + jobsczOwnID + "/", http.ErrUseLastResponse},
		{"https://www.jobs.cz/prace/", http.ErrUseLastResponse},
		{"https://beta.jobs.cz/rpd/" + jobsczBareID + "/", http.ErrUseLastResponse},
		{"https://other.example/pd/" + jobsczBareID + "/", http.ErrUseLastResponse},
	} {
		redirect, err := http.NewRequestWithContext(ctx, http.MethodGet, tc.target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := jobsCzClient().httpClient.CheckRedirect(redirect, []*http.Request{posting}); !errors.Is(err, tc.want) {
			t.Errorf("redirect to %s returned %v, want %v", tc.target, err, tc.want)
		}
	}
}

// jobsczTransport answers a request by its URL.
type jobsczTransport func(*http.Request) *http.Response

func (f jobsczTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestJobsCzReadsAPostingOnItsEmployersProfile(t *testing.T) {
	profile := "/fp/firma-a-s-1318325/" + jobsczOwnID + "/"
	client := jobsCzClient()
	client.httpClient.Transport = jobsczTransport(func(r *http.Request) *http.Response {
		if got := r.Header.Get("Cookie"); got != jobsczHeaders["Cookie"] {
			t.Errorf("request for %s carried cookie %q", r.URL, got)
		}
		resp := &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {profile + "?searchId="}}, Body: http.NoBody, Request: r}
		if r.URL.Path == profile {
			resp.StatusCode, resp.Header = http.StatusOK, http.Header{}
			resp.Body = io.NopCloser(strings.NewReader(jobsczFixture(t, "detail_own.html")))
		}
		return resp
	})
	job, ok, err := jobscz{http: client}.detail(context.Background(), jobsczItem{ID: jobsczOwnID})
	if err != nil || !ok {
		t.Fatalf("detail = %v, %v; want the posting", ok, err)
	}
	if job.URL != jobsczPostingURL(jobsczOwnID) || job.Company != "Wereldo.com, s.r.o." || job.Description == "" {
		t.Errorf("job = %+v", job)
	}
}

func TestJobsCzStoredPostingStaysWhenItsCardTurnsPartner(t *testing.T) {
	f := jobsczWorld(t)
	jobs, err := jobscz{http: f}.FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	// Deferred refreshes an open row and never reopens a closed one, which SeenRefresh would.
	if j := jobsByID(jobs)[jobsczPartnerID]; !j.Deferred || j.SeenRefresh {
		t.Errorf("the stored posting is not refreshed by identity alone: %+v", j)
	}
}

func TestJobsCzPostingsPastTheBudgetKeepTheirIdentity(t *testing.T) {
	f := jobsczWorld(t)
	f.errs = nil
	f.pages[jobsczPostingURL(jobsczBareID)] = jobsczFixture(t, "detail_own.html")
	jobs, err := jobscz{http: f, detailBudget: 1}.FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	byID := jobsByID(jobs)
	if j := byID[jobsczBareID]; j.Deferred || j.Description == "" {
		t.Errorf("the newest posting was not read first: %+v", j)
	}
	if j := byID[jobsczOwnID]; !j.Deferred {
		t.Errorf("the posting past the budget lost its identity: %+v", j)
	}
}

func TestJobsCzPartnerPageFoundOnProbeKeepsItsIdentity(t *testing.T) {
	f := jobsczWorld(t)
	jobs, err := jobscz{http: f}.FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	// The bare card resolves to a confirmed partner redirect and is probed once.
	if f.asked("/rpd/"+jobsczBareID) != 1 {
		t.Errorf("probes of the partner page = %d, want 1", f.asked("/rpd/"+jobsczBareID))
	}
	if j := jobsByID(jobs)[jobsczBareID]; !j.Deferred || j.URL != jobsczPostingURL(jobsczBareID) {
		t.Errorf("the partner's posting is not passed on by identity: %+v", j)
	}
}

// jobsczSplitWorld is a site whose first IT field holds 1,430 postings, more than one query reaches:
// 100 in each region, five of them shared with the next one.
func jobsczSplitWorld(t *testing.T) *jobsczFake {
	t.Helper()
	f := jobsczWorld(t)
	field := jobsczITFields[0]
	f.pages[jobsczQuery("", field, 1)] = jobsczGenerated(1430, 0, 0)
	f.pages[jobsczQuery("", "", 2)] = jobsczGenerated(1430, 0, 0)
	for i, region := range jobsczRegions {
		for n := 1; n <= 4; n++ {
			from := (n - 1) * jobsczPageSize
			f.pages[jobsczQuery(region, field, n)] = jobsczGenerated(100, i*95+from, i*95+min(from+jobsczPageSize, 100))
		}
	}
	return f
}

// jobsczGenerated is a listing page that states total and carries the cards numbered from..to.
func jobsczGenerated(total, from, to int) string {
	page := fmt.Sprintf("Našli jsme <strong>%d</strong> nabídek", total)
	for i := from; i < to; i++ {
		page += fmt.Sprintf(`<article data-jobad-id="%d"></article>`, 2001000000+i)
	}
	return page
}

func TestJobsCzOversizedFieldIsSplitByRegion(t *testing.T) {
	f := jobsczSplitWorld(t)
	items, err := jobscz{http: f}.list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1430 {
		t.Errorf("items = %d, want the 1,430 postings once across %d regions", len(items), len(jobsczRegions))
	}
	for _, region := range jobsczRegions {
		if f.asked("/prace/"+region+"/") != 4 {
			t.Errorf("region %s asked %d times, want its 4 pages", region, f.asked("/prace/"+region+"/"))
		}
	}
	// The unsplit field is not walked past its first page.
	if f.asked("/prace/?field[0]="+jobsczITFields[0]+"&page=2") != 0 {
		t.Error("the oversized field was walked whole")
	}
}

func TestJobsCzReadsASliceOfOnePosting(t *testing.T) {
	f := jobsczWorld(t)
	f.pages[jobsczQuery("", jobsczITFields[0], 1)] = jobsczOneListing
	f.pages[jobsczQuery("", "", 2)] = jobsczOneListing
	items, err := jobscz{http: f}.list(context.Background())
	if err != nil || len(items) != 1 || items[0].ID != jobsczBareID {
		t.Errorf("items = %+v, %v; want the single posting", items, err)
	}
}

func TestJobsCzEmptyListingFails(t *testing.T) {
	f := &jobsczFake{pages: map[string]string{jobsczQuery("", "", 2): jobsczEmptyListing}}
	for _, fld := range jobsczFields {
		f.pages[jobsczQuery("", fld, 1)] = jobsczEmptyListing
	}
	if _, err := (jobscz{http: f}).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a listing that read nothing succeeded")
	}
}

func TestJobsCzEmptyLastPageEndsTheSlice(t *testing.T) {
	f := jobsczWorld(t)
	field := jobsczITFields[0]
	f.pages[jobsczQuery("", field, 1)] = jobsczGenerated(62, 0, 30)
	f.pages[jobsczQuery("", field, 2)] = jobsczGenerated(62, 30, 60)
	f.pages[jobsczQuery("", field, 3)] = jobsczGenerated(62, 0, 0)
	f.pages[jobsczQuery("", "", 2)] = jobsczGenerated(62, 0, 0)
	if items, err := (jobscz{http: f}).list(context.Background()); err != nil || len(items) != 60 {
		t.Errorf("list = %d postings, %v; want the 60 the pages carry", len(items), err)
	}
}

// A list that finished short would close the live postings it missed, so it has to fail.
func TestJobsCzCutListingFails(t *testing.T) {
	field := jobsczITFields[0]
	for name, tc := range map[string]struct {
		cut  func(*jobsczFake)
		want string
	}{
		"a field names fewer postings than it states": {func(f *jobsczFake) {
			f.pages[jobsczQuery("", field, 1)] = jobsczListing(t, "20")
		}, "named 3 of the 20 postings it states"},
		"a field answers with the search form": {func(f *jobsczFake) {
			f.pages[jobsczQuery("", jobsczFields[0], 1)] = jobsczSearchForm
		}, "states no number of postings"},
		"a later page answers with the search form": {func(f *jobsczFake) {
			f.pages[jobsczQuery(jobsczRegions[0], field, 4)] = jobsczSearchForm
		}, "page 4 states no number of postings"},
		"a page before the last has no card": {func(f *jobsczFake) {
			f.pages[jobsczQuery(jobsczRegions[0], field, 3)] = jobsczGenerated(100, 0, 0)
		}, "page 3 of 4 has no card"},
		"the regions miss a part of their field": {func(f *jobsczFake) {
			f.pages[jobsczQuery("", field, 1)] = jobsczGenerated(1600, 0, 0)
		}, "named 1430 of the 1600 postings it states"},
		"a region is larger than the search reaches": {func(f *jobsczFake) {
			f.pages[jobsczQuery(jobsczRegions[0], field, 1)] = jobsczGenerated(1351, 0, 0)
		}, "more than the search reaches"},
		"the fields miss a part of the catalogue": {func(f *jobsczFake) {
			f.pages[jobsczQuery("", "", 2)] = jobsczGenerated(1600, 0, 0)
		}, "the fields named 1430 of the 1600 postings"},
		"the size of the catalogue is not stated": {func(f *jobsczFake) {
			f.pages[jobsczQuery("", "", 2)] = jobsczSearchForm
		}, "states no number of postings"},
	} {
		t.Run(name, func(t *testing.T) {
			f := jobsczSplitWorld(t)
			tc.cut(f)
			items, err := jobscz{http: f}.list(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("list = %d postings, %v; want an error with %q", len(items), err, tc.want)
			}
		})
	}
}

func TestJobsCzFailedPageFailsTheCrawl(t *testing.T) {
	f := jobsczWorld(t)
	delete(f.pages, jobsczQuery("", jobsczFields[3], 1))
	if _, err := (jobscz{http: f}).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a listing page that failed did not fail the crawl")
	}
}

func TestJobsCzPartialDetailOutagePreservesIdentity(t *testing.T) {
	f := jobsczWorld(t)
	f.errs[jobsczPostingURL(jobsczBareID)] = errors.New("unavailable")
	jobs, err := (jobscz{http: f}).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if j := jobsByID(jobs)[jobsczBareID]; !j.Deferred || j.URL != jobsczPostingURL(jobsczBareID) {
		t.Errorf("the unread posting lost its identity: %+v", jobs)
	}
}

func TestJobsCzCrawlThatReadNothingFails(t *testing.T) {
	f := jobsczWorld(t)
	f.errs[jobsczPostingURL(jobsczOwnID)] = errors.New("unavailable")
	f.errs[jobsczPostingURL(jobsczBareID)] = errors.New("unavailable")
	s := jobscz{http: f}
	if jobs, err := s.FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id == jobsczBareID }); err == nil {
		t.Fatalf("an entirely unreadable detail batch reported %d jobs", len(jobs))
	}
}

func TestJobsCzConfirmedAbsencesCountAsAnswers(t *testing.T) {
	f := jobsczWorld(t)
	delete(f.pages, jobsczPostingURL(jobsczOwnID))
	jobs, err := (jobscz{http: f}).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("a gone posting and a partner redirect failed the crawl: %v", err)
	}
	if _, ok := jobsByID(jobs)[jobsczOwnID]; ok {
		t.Errorf("the gone posting was passed on: %+v", jobs)
	}
}

func TestJobsCzSalary(t *testing.T) {
	cases := []struct {
		in       string
		lo, hi   int
		cur, per string
	}{
		{"50 000 \u200d–\u200d 85 000 Kč", 50000, 85000, "CZK", "month"},
		{"34 200 Kč", 34200, 34200, "CZK", "month"},
		{"250 – 300 Kč/hod", 250, 300, "CZK", "hour"},
		{"3 000 – 4 000 EUR", 3000, 4000, "EUR", "month"},
		{"", 0, 0, "", ""},
		{"dohodou", 0, 0, "", ""},
		{"50 000 USD", 0, 0, "", ""},
	}
	for _, c := range cases {
		lo, hi, cur, per := jobsczSalary(c.in)
		got := [...]any{deref(lo), deref(hi), cur, per}
		want := [...]any{jobsczWantInt(c.lo), jobsczWantInt(c.hi), c.cur, c.per}
		if got != want {
			t.Errorf("jobsczSalary(%q) = %v, want %v", c.in, got, want)
		}
	}
}

// jobsczWantInt is the expected pay figure as deref reports it: nil when none is stated.
func jobsczWantInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func TestJobsCzEmploymentTypeAndWorkMode(t *testing.T) {
	for in, want := range map[string]string{
		"Práce na plný úvazek":                           "full_time",
		"Práce na zkrácený úvazek":                       "part_time",
		"Práce na plný úvazek, práce na zkrácený úvazek": "",
		"Práce na dohodu (DPP/DPČ)":                      "contract",
		"Práce na živnostenský list":                     "contract",
		"Stáž, praxe a trainee programy":                 "internship",
		"":                                               "",
	} {
		if got := jobsczEmploymentType([]string{in}); got != want {
			t.Errorf("jobsczEmploymentType(%q) = %q, want %q", in, got, want)
		}
	}
	for _, c := range []struct {
		tags []string
		want string
	}{
		{[]string{"Možnost občasné práce z domova"}, "hybrid"},
		{[]string{"Možnost práce z domova", "Práce převážně z domova"}, "remote"},
		{[]string{"Flexibilní pracovní doba"}, ""},
	} {
		if got := jobsczWorkMode(c.tags); got != c.want {
			t.Errorf("jobsczWorkMode(%v) = %q, want %q", c.tags, got, c.want)
		}
	}
}

func TestJobsCzQuery(t *testing.T) {
	for _, c := range []struct {
		region, field string
		page          int
		want          string
	}{
		{"", "", 2, "https://www.jobs.cz/prace/?page=2"},
		{"", "200900011", 1, "https://www.jobs.cz/prace/?field[0]=200900011&page=1"},
		{"praha", "200900026", 3, "https://www.jobs.cz/prace/praha/?field[0]=200900026&locality[radius]=0&page=3"},
		{"zahranici", "200900001", 1, "https://www.jobs.cz/prace/zahranici/?field[0]=200900001&page=1"},
	} {
		if got := jobsczQuery(c.region, c.field, c.page); got != c.want {
			t.Errorf("jobsczQuery(%q, %q, %d) = %s, want %s", c.region, c.field, c.page, got, c.want)
		}
	}
}
