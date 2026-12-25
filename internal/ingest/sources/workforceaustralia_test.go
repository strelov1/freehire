package sources

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"syscall"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// testdata/workforceaustralia/page.json is a live search answer (excludeExternal=true, newest
// first) fetched 2026-12-17 from the crawl host, cut to five rows with the employer token redacted,
// the descriptions shortened and totalCount set to the rows kept.

type wfaFake struct {
	pages map[int][]byte // page number -> answer; an absent page answers an empty result
	urls  []string
	err   map[int]error
	// resets counts, per page, the next requests whose connection breaks off mid-body.
	resets map[int]int
}

func (f *wfaFake) GetJSON(_ context.Context, u string, v any) error {
	f.urls = append(f.urls, u)
	parsed, _ := url.Parse(u)
	page, _ := strconv.Atoi(parsed.Query().Get("pageNumber"))
	if f.resets[page] > 0 {
		f.resets[page]--
		return &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
	}
	if err := f.err[page]; err != nil {
		return err
	}
	body, ok := f.pages[page]
	if !ok {
		body = []byte(`{"totalCount":0,"results":[]}`)
	}
	return json.Unmarshal(body, v)
}

func fastWFA(f *wfaFake) workforceaustralia {
	s := NewWorkforceAustralia(f).(workforceaustralia)
	s.limiter = noWait{}
	return s
}

// wfaRows builds n synthetic rows with consecutive ids from first.
func wfaRows(first, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprintf(`{"result":{"vacancyId":%d,"title":"Role %d","employerName":"Acme","description":"Body","suburb":"PERTH","state":"WA","postCode":"6000","creationDate":"2026-12-16T01:00:00","expiryDate":"2027-01-16T11:00:00","workType":{"code":"F"},"tenure":{"code":"P"},"salary":{"code":"SLNS","label":"Not Specified"}}}`, first+i, first+i)
	}
	return out
}

func wfaPage(total, first, n int) []byte {
	return []byte(fmt.Sprintf(`{"totalCount":%d,"results":[%s]}`, total, wfaRows(first, n)))
}

func TestWorkforceAustraliaReadsLiveRows(t *testing.T) {
	body, err := os.ReadFile("testdata/workforceaustralia/page.json")
	if err != nil {
		t.Fatal(err)
	}
	f := &wfaFake{pages: map[int][]byte{1: body}}
	jobs, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{Provider: "workforceaustralia"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 5 {
		t.Fatalf("got %d jobs, want 5", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "2356261219" || j.URL != "https://www.workforceaustralia.gov.au/individuals/jobs/details/2356261219" {
		t.Errorf("identity = %q %q", j.ExternalID, j.URL)
	}
	if j.Title != "Cabinet Maker" || j.Company != "11 Recruitment Pty Ltd" {
		t.Errorf("title/company = %q / %q", j.Title, j.Company)
	}
	if j.Location != "Malaga, WA 6090" {
		t.Errorf("location = %q", j.Location)
	}
	if len(j.Countries) != 1 || j.Countries[0] != "au" {
		t.Errorf("countries = %v", j.Countries)
	}
	if j.EmploymentType != "full_time" {
		t.Errorf("employment = %q", j.EmploymentType)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02T15:04") != "2026-12-17T03:43" {
		t.Errorf("posted = %v", j.PostedAt)
	}
	if j.ApplicationDeadline == nil || j.ApplicationDeadline.Format("2006-01-02T15:04") != "2027-01-18T11:00" {
		t.Errorf("deadline = %v", j.ApplicationDeadline)
	}
	if j.SalaryMin != nil || j.IsTechHint {
		t.Errorf("unspecified pay or a tech hint was set: %+v", j)
	}
	if j.Description == "" || j.Description[0] != '<' {
		t.Errorf("description is not HTML: %q", j.Description)
	}
	ba := jobs[1] // "$80,001 - $100,000"
	if ba.SalaryMin == nil || *ba.SalaryMin != 80000 || *ba.SalaryMax != 100000 || ba.SalaryCurrency != "AUD" || ba.SalaryPeriod != "year" {
		t.Errorf("bucket salary = %v-%v %s/%s", ba.SalaryMin, ba.SalaryMax, ba.SalaryCurrency, ba.SalaryPeriod)
	}
}

func TestWorkforceAustraliaWalksToTheShortPage(t *testing.T) {
	// 130 rows over two pages; row 100 repeats on page 2 (a sort tie across the boundary).
	f := &wfaFake{pages: map[int][]byte{
		1: wfaPage(130, 1, 100),
		2: wfaPage(130, 100, 31),
	}}
	jobs, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 130 || len(f.urls) != 2 {
		t.Fatalf("jobs = %d, requests = %d; want 130 jobs in 2 requests", len(jobs), len(f.urls))
	}
	u, _ := url.Parse(f.urls[0])
	q := u.Query()
	if q.Get("excludeExternal") != "true" || q.Get("pageSize") != "100" || q.Get("sort") != "DateAddedDescending" || q.Get("pageNumber") != "1" {
		t.Errorf("first request = %s", f.urls[0])
	}
}

func TestWorkforceAustraliaARepeatedFullPageDoesNotEndTheWalk(t *testing.T) {
	// Page 2 is nothing but rows page 1 already held; only the raw count may end the walk.
	f := &wfaFake{pages: map[int][]byte{
		1: wfaPage(150, 1, 100),
		2: wfaPage(150, 1, 100),
		3: wfaPage(150, 101, 50),
	}}
	jobs, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 150 {
		t.Errorf("got %d jobs, want 150", len(jobs))
	}
}

func TestWorkforceAustraliaFailsOnATruncatedWalk(t *testing.T) {
	f := &wfaFake{pages: map[int][]byte{1: wfaPage(5000, 1, 100), 2: wfaPage(5000, 101, 20)}}
	if _, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a walk that read 120 of 5000 reported rows succeeded")
	}
}

func TestWorkforceAustraliaFailsWhenAnyPageFails(t *testing.T) {
	f := &wfaFake{
		pages: map[int][]byte{1: wfaPage(250, 1, 100), 3: wfaPage(250, 201, 50)},
		err:   map[int]error{2: fmt.Errorf("connection reset by peer")},
	}
	if _, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a later page failing did not fail the board")
	}
}

// asked counts the requests the fake saw for one page.
func (f *wfaFake) asked(page int) int {
	n := 0
	for _, u := range f.urls {
		if parsed, _ := url.Parse(u); parsed.Query().Get("pageNumber") == strconv.Itoa(page) {
			n++
		}
	}
	return n
}

func TestWorkforceAustraliaAsksAgainForAPageTheNetworkBrokeOff(t *testing.T) {
	f := &wfaFake{
		pages:  map[int][]byte{1: wfaPage(250, 1, 100), 2: wfaPage(250, 101, 100), 3: wfaPage(250, 201, 50)},
		resets: map[int]int{2: wfaPageAttempts - 1},
	}
	jobs, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 250 || f.asked(2) != wfaPageAttempts {
		t.Errorf("%d jobs after %d asks for page 2, want 250 after %d", len(jobs), f.asked(2), wfaPageAttempts)
	}
}

func TestWorkforceAustraliaFailsWhenAPageKeepsBreakingOff(t *testing.T) {
	f := &wfaFake{
		pages:  map[int][]byte{1: wfaPage(250, 1, 100), 2: wfaPage(250, 101, 100), 3: wfaPage(250, 201, 50)},
		resets: map[int]int{2: wfaPageAttempts},
	}
	if _, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a page that broke off on every attempt did not fail the board")
	}
	if f.asked(2) != wfaPageAttempts {
		t.Errorf("page 2 asked %d times, want %d", f.asked(2), wfaPageAttempts)
	}
}

func TestWorkforceAustraliaDoesNotAskAgainAfterANonNetworkError(t *testing.T) {
	// A status or decode error is final: the shared client has already retried what can recover.
	f := &wfaFake{
		pages: map[int][]byte{1: wfaPage(250, 1, 100), 3: wfaPage(250, 201, 50)},
		err:   map[int]error{2: &StatusError{Method: "GET", Code: 500, URL: "page 2"}},
	}
	if _, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a failing page did not fail the board")
	}
	if f.asked(2) != 1 {
		t.Errorf("page 2 asked %d times, want 1", f.asked(2))
	}
}

func TestWorkforceAustraliaFailsAtTheWindowWithoutAnEnd(t *testing.T) {
	f := &wfaFake{pages: map[int][]byte{}}
	full := wfaPage(1000000, 1, 100)
	for p := 1; p <= wfaMaxPages; p++ {
		f.pages[p] = full
	}
	if _, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("reaching the 1000-page window with a full page succeeded")
	}
}

func TestWorkforceAustraliaRefreshesRowsWithoutEmployerByIdentity(t *testing.T) {
	body := []byte(`{"totalCount":2,"results":[{"result":{"vacancyId":1,"title":"A","employerName":"","description":"x"}},{"result":{"vacancyId":2,"title":"B","employerName":"Co","description":"y"}}]}`)
	f := &wfaFake{pages: map[int][]byte{1: body}}
	jobs, err := fastWFA(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || !jobs[0].SeenRefresh || jobs[0].ExternalID != "1" || jobs[1].ExternalID != "2" || jobs[1].SeenRefresh {
		t.Errorf("jobs = %+v, want row 1 refreshed by identity and row 2 stored", jobs)
	}
}

func TestWorkforceAustraliaSalaryBuckets(t *testing.T) {
	cases := []struct {
		label    string
		min, max int // 0 = nil
	}{
		{"$60,001 - $80,000", 60000, 80000},
		{">$100,000", 100000, 0},
		{"<$40,000", 0, 40000},
		{"$0 - $40,000", 0, 40000},
		{"Not Specified", 0, 0},
		{"Above Award", 0, 0},
		{"Hourly Rate", 0, 0},
	}
	for _, c := range cases {
		lo, hi := wfaSalary(c.label)
		got := [2]int{}
		if lo != nil {
			got[0] = *lo
		}
		if hi != nil {
			got[1] = *hi
		}
		if got != [2]int{c.min, c.max} {
			t.Errorf("%q = %v, want [%d %d]", c.label, got, c.min, c.max)
		}
	}
}

func TestWorkforceAustraliaIsAFullCatalogAggregator(t *testing.T) {
	if !slices.Contains(FullCatalogProviders(All(nil)), "workforceaustralia") {
		t.Error("FullCatalogProviders(All(nil)) should include workforceaustralia")
	}
}

// A 100-row page weighs ~400 KB and took 3-8 s from the crawl host; the first production walk
// failed when one page passed the standard 15 s client timeout, until the adapter was handed
// the long-timeout transport.
func TestWorkforceAustraliaUsesTheLongTimeoutClient(t *testing.T) {
	src, ok := All(NewClient())["workforceaustralia"].(workforceaustralia)
	if !ok {
		t.Fatalf("workforceaustralia is %T", All(NewClient())["workforceaustralia"])
	}
	c, ok := src.http.(*Client)
	if !ok {
		t.Fatalf("workforceaustralia's client is %T, want *Client", src.http)
	}
	if c.httpClient.Timeout != longTimeout {
		t.Errorf("httpClient.Timeout = %v, want the long-timeout transport's %v", c.httpClient.Timeout, longTimeout)
	}
}
