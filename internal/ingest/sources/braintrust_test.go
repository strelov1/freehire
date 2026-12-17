package sources

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/html"
)

// The fixtures under testdata/braintrust are trimmed from live app.usebraintrust.com pages fetched
// 2026-12-17: list.html is /jobs cut to four cards (two undisclosed-client or freelance, one
// employee role, one named enterprise client) with the creation times the flight payload carries;
// detail-turing / detail-employee / detail-closed are posting pages cut to their main column.

type braintrustFake struct {
	mu     sync.Mutex
	list   func(page int) string
	inline map[string]string // url -> markup, taking precedence over pages
	pages  map[string]string // url -> file
	fail   map[string]error
	hits   []string
}

func (f *braintrustFake) GetText(_ context.Context, u string) (string, error) {
	f.mu.Lock()
	f.hits = append(f.hits, u)
	f.mu.Unlock()
	if err := f.fail[u]; err != nil {
		return "", err
	}
	var page int
	if _, err := fmt.Sscanf(strings.TrimPrefix(u, braintrustBase), "/jobs?page=%d", &page); err != nil {
		return "", fmt.Errorf("unexpected url %s", u)
	}
	return f.list(page), nil
}

func (f *braintrustFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.hits = append(f.hits, u)
	f.mu.Unlock()
	if err := f.fail[u]; err != nil {
		return nil, err
	}
	if markup, ok := f.inline[u]; ok {
		return html.Parse(strings.NewReader(markup))
	}
	file, ok := f.pages[u]
	if !ok {
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	}
	b, err := os.ReadFile(fmt.Sprintf("testdata/braintrust/%s", file))
	if err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(string(b)))
}

func braintrustFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("testdata/braintrust/%s", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newBraintrustFake(t *testing.T) *braintrustFake {
	t.Helper()
	list := braintrustFile(t, "list.html")
	return &braintrustFake{
		list: func(int) string { return list },
		pages: map[string]string{
			braintrustBase + "/jobs/17884": "detail-turing.html",
			braintrustBase + "/jobs/19233": "detail-employee.html",
			braintrustBase + "/jobs/19305": "detail-closed.html",
		},
	}
}

func fastBraintrust(f *braintrustFake) braintrust {
	s := NewBraintrust(f).(braintrust)
	s.limiter = noWait{}
	return s
}

func TestBraintrustListSkipsTheUndisclosedClientAndReadsCards(t *testing.T) {
	f := newBraintrustFake(t)
	cards, err := fastBraintrust(f).list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 3 {
		t.Fatalf("got %d cards, want 3 (the Leading AI Lab one is left out)", len(cards))
	}
	by := map[string]braintrustCard{}
	for _, c := range cards {
		by[c.id] = c
	}
	tu := by["17884"]
	if tu.company != "Turing" || tu.title != "Dermatologist - AI Training" || tu.jobType != "Freelance" ||
		tu.rate != "$145/hr" || tu.location != "United States only" || tu.hours != 20 {
		t.Errorf("turing card = %+v", tu)
	}
	if tu.created == nil || tu.created.Format("2006-01-02") != "2026-12-16" {
		t.Errorf("created = %v", tu.created)
	}
	if by["19233"].jobType != "Employee" || by["19305"].company != "Deloitte" {
		t.Errorf("cards = %+v / %+v", by["19233"], by["19305"])
	}
}

func TestBraintrustWalkEndsWhereTheListWraps(t *testing.T) {
	f := newBraintrustFake(t)
	one := braintrustFile(t, "list.html")
	two := strings.NewReplacer("17884", "17000", "19233", "17001", "19305", "17002", "19304", "17003").Replace(one)
	f.list = func(page int) string {
		if page == 1 {
			return one
		}
		return two // page 2 is new, every page after it wraps to page 1's ids
	}
	f.list = func(page int) string {
		switch page {
		case 1:
			return one
		case 2:
			return two
		default:
			return one
		}
	}
	cards, err := fastBraintrust(f).list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 6 || len(f.hits) != 3 {
		t.Errorf("cards = %d, pages walked = %d; want 6 cards over 3 pages", len(cards), len(f.hits))
	}
}

func TestBraintrustListFailures(t *testing.T) {
	f := newBraintrustFake(t)
	f.fail = map[string]error{braintrustBase + "/jobs?page=1": fmt.Errorf("reset")}
	if _, err := fastBraintrust(f).list(context.Background()); err == nil {
		t.Error("a failing first page did not fail the crawl")
	}
	f = newBraintrustFake(t)
	one := braintrustFile(t, "list.html")
	f.list = func(page int) string {
		if page == 1 {
			return one
		}
		return "<html></html>"
	}
	f.fail = map[string]error{braintrustBase + "/jobs?page=2": fmt.Errorf("reset")}
	if _, err := fastBraintrust(f).list(context.Background()); err == nil {
		t.Error("a failing later page did not fail the crawl")
	}
	f.fail = nil
	if _, err := fastBraintrust(f).list(context.Background()); err == nil {
		t.Error("an unreadable later page ended the walk as a success")
	}
	f = newBraintrustFake(t)
	f.list = func(int) string { return "<html><body>moved</body></html>" }
	if _, err := fastBraintrust(f).list(context.Background()); err == nil {
		t.Error("a list with no card succeeded")
	}
	f = newBraintrustFake(t)
	f.list = func(int) string {
		return braintrustFile(t, "list.html") + `<article data-job-card="99999"><h3>Orphan role</h3></article>`
	}
	if _, err := fastBraintrust(f).list(context.Background()); err == nil {
		t.Error("an identified card without an employer was dropped, not refused")
	}
	f = newBraintrustFake(t)
	n := 0
	f.list = func(int) string {
		n++
		return strings.NewReplacer("17884", fmt.Sprint(30000+n), "19233", fmt.Sprint(40000+n), "19305", fmt.Sprint(50000+n)).Replace(braintrustFile(t, "list.html"))
	}
	if _, err := fastBraintrust(f).list(context.Background()); err == nil {
		t.Error("an endless list succeeded")
	}
}

func TestBraintrustDetail(t *testing.T) {
	f := newBraintrustFake(t)
	jobs, err := fastBraintrust(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Job{}
	for _, j := range jobs {
		by[j.ExternalID] = j
	}
	if _, ok := by["19305"]; ok {
		t.Error("a posting whose page says it is closed was yielded")
	}
	tu := by["17884"]
	if tu.URL != braintrustBase+"/jobs/17884" || tu.Company != "Turing" || tu.EmploymentType != "contract" {
		t.Errorf("turing = %+v", tu)
	}
	if !strings.Contains(tu.Description, "dermatology") || strings.Contains(tu.Description, "Similar jobs") {
		t.Errorf("description = %q", tu.Description)
	}
	if tu.SalaryMin == nil || *tu.SalaryMin != 145 || *tu.SalaryMax != 145 || tu.SalaryCurrency != "USD" || tu.SalaryPeriod != "hour" {
		t.Errorf("salary = %v %v %s %s", tu.SalaryMin, tu.SalaryMax, tu.SalaryCurrency, tu.SalaryPeriod)
	}
	if tu.CompanyWebsite != "https://www.turing.com/" {
		t.Errorf("website = %q", tu.CompanyWebsite)
	}
	if tu.PostedAt == nil || tu.IsTechHint {
		t.Errorf("posted/hint = %v %v", tu.PostedAt, tu.IsTechHint)
	}
	em := by["19233"]
	if em.EmploymentType != "full_time" || em.SalaryPeriod != "year" || em.SalaryMin == nil || *em.SalaryMin != 170000 || *em.SalaryMax != 200000 {
		t.Errorf("employee = %+v", em)
	}
}

func TestBraintrustSeenPostingsCostNoPageRequest(t *testing.T) {
	f := newBraintrustFake(t)
	jobs, err := fastBraintrust(f).FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id != "17884" })
	if err != nil {
		t.Fatal(err)
	}
	refreshed := 0
	for _, j := range jobs {
		if j.SeenRefresh {
			refreshed++
		}
	}
	if refreshed != 2 || len(jobs) != 3 {
		t.Errorf("refreshed %d of %d, want 2 of 3", refreshed, len(jobs))
	}
	for _, h := range f.hits {
		if strings.Contains(h, "/jobs/19233") || strings.Contains(h, "/jobs/19305") {
			t.Errorf("a stored posting's page was fetched: %s", h)
		}
	}
}

func TestBraintrustFailsWhenNoPostingPageAnswers(t *testing.T) {
	f := newBraintrustFake(t)
	f.fail = map[string]error{}
	for _, id := range []string{"17884", "19233", "19305"} {
		f.fail[braintrustBase+"/jobs/"+id] = fmt.Errorf("reset")
	}
	if _, err := fastBraintrust(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a crawl that read none of the listed pages succeeded")
	}
}

func TestBraintrustSalary(t *testing.T) {
	cases := []struct {
		in       string
		lo, hi   int
		period   string
		wantNone bool
	}{
		{"$45 – 55/hr", 45, 55, "hour", false},
		{"$145/hr", 145, 145, "hour", false},
		{"$170k – 200k/yr", 170000, 200000, "year", false},
		{"$80k – 100k/yr", 80000, 100000, "year", false},
		{"$100 – 150k/yr", 100000, 150000, "year", false},
		{"$170,000 – $200,000/yr", 170000, 200000, "year", false},
		{"$100/day", 100, 100, "day", false},
		{"$40/wk", 0, 0, "", true},
		{"Negotiable", 0, 0, "", true},
		{"", 0, 0, "", true},
		{"$200 – 100/hr", 0, 0, "", true},
	}
	for _, c := range cases {
		lo, hi, period := braintrustSalary(c.in)
		if c.wantNone {
			if lo != nil || hi != nil || period != "" {
				t.Errorf("%q = %v %v %q, want none", c.in, lo, hi, period)
			}
			continue
		}
		if lo == nil || hi == nil || *lo != c.lo || *hi != c.hi || period != c.period {
			t.Errorf("%q = %v %v %q, want %d-%d %s", c.in, lo, hi, period, c.lo, c.hi, c.period)
		}
	}
}

func TestBraintrustIsAFullCatalogAggregator(t *testing.T) {
	if !slices.Contains(FullCatalogProviders(All(nil)), "braintrust") {
		t.Error("FullCatalogProviders(All(nil)) should include braintrust")
	}
}

func TestBraintrustAPageWithoutADescriptionIsDeferredNotACrash(t *testing.T) {
	f := newBraintrustFake(t)
	f.inline = map[string]string{braintrustBase + "/jobs/17884": "<html><body><main><h1>x</h1></main></body></html>"}
	if _, ok, err := fastBraintrust(f).detail(context.Background(), braintrustCard{id: "17884", title: "t", company: "c"}); ok || err == nil {
		t.Errorf("ok=%v err=%v, want an error for a page with no description", ok, err)
	}
}
