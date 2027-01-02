package sources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/strelov1/freehire/internal/platform/json"
)

// mcfFake serves the pages it holds by number and, past the last, an empty one that states the same
// total, as the portal does. A page it does not hold is refused for good, and one in refusals that
// many times first. A refusal is refusal's body, or a 503 without one. An answer is kept under its
// address and given again there.
type mcfFake struct {
	mu       sync.Mutex
	pages    map[int]string
	refusals map[int]int
	refusal  string
	kept     map[string]string
}

func (f *mcfFake) GetJSON(_ context.Context, raw string, v any) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(u.Query().Get("page"))
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if body, ok := f.kept[raw]; ok {
		return json.Unmarshal([]byte(body), v)
	}
	body, ok := f.pages[n]
	if len(f.pages) > 0 {
		if last := slices.Max(slices.Collect(maps.Keys(f.pages))); n > last {
			var page mcfPage
			if err := json.Unmarshal([]byte(f.pages[last]), &page); err != nil {
				return err
			}
			body, ok = fmt.Sprintf(`{"results":[],"total":%d}`, page.Total), true
		}
	}
	if !ok || f.refusals[n] > 0 {
		f.refusals[n]--
		if f.refusal == "" {
			return &StatusError{Method: http.MethodGet, URL: raw, Code: http.StatusServiceUnavailable}
		}
		body = f.refusal
	}
	if f.kept == nil {
		f.kept = map[string]string{}
	}
	f.kept[raw] = body
	return json.Unmarshal([]byte(body), v)
}

// crawlMCF runs the adapter over f without its pace, and returns what it emitted beside its error.
func crawlMCF(f *mcfFake) ([]Job, error) {
	if f.refusals == nil {
		f.refusals = map[int]int{}
	}
	return mycareersfuture{http: f}.Fetch(context.Background(), CompanyEntry{})
}

// mcfPortal is the portal listing the postings numbered from 0 to total.
func mcfPortal(t *testing.T, total int) *mcfFake {
	t.Helper()
	f := &mcfFake{pages: map[int]string{}}
	for from := 0; from < total; from += mcfPageSize {
		f.pages[from/mcfPageSize] = mcfListing(t, total, mcfPostings(from, min(from+mcfPageSize, total)))
	}
	return f
}

// mcfPostings are the postings numbered from from to to.
func mcfPostings(from, to int) []mcfPosting {
	var postings []mcfPosting
	for i := from; i < to; i++ {
		p := mcfPosting{UUID: fmt.Sprintf("u%d", i), Title: "Role"}
		p.PostedCompany.Name = "Acme"
		postings = append(postings, p)
	}
	return postings
}

func mcfListing(t *testing.T, total int, postings []mcfPosting) string {
	t.Helper()
	body, err := json.Marshal(mcfPage{Total: total, Results: postings})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestMyCareersFutureMapsAPosting(t *testing.T) {
	f := &mcfFake{pages: map[int]string{0: `{"results":[
{"uuid":"7386f4f23f6bab00d906bb9e0f33e4b4","title":"Software Engineer","description":"<p>Build &amp; ship.</p>","postedCompany":{"name":"Royal Org Pte Ltd"},"address":{"isOverseas":false},"metadata":{"newPostingDate":"2026-06-18","expiryDate":"2099-07-02"}}
],"total":1}`}}
	jobs, err := crawlMCF(f)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "7386f4f23f6bab00d906bb9e0f33e4b4" || j.Company != "Royal Org Pte Ltd" {
		t.Errorf("bad mapping: %+v", j)
	}
	if j.URL != "https://www.mycareersfuture.gov.sg/job/7386f4f23f6bab00d906bb9e0f33e4b4" {
		t.Errorf("URL = %q", j.URL)
	}
	if j.Location != "Singapore" {
		t.Errorf("Location = %q, want Singapore", j.Location)
	}
	if j.Description != "<p>Build &amp; ship.</p>" {
		t.Errorf("Description = %q", j.Description)
	}
	if j.PostedAt == nil || !j.PostedAt.Equal(time.Date(2026, 6, 18, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("PostedAt = %v, want 2026-06-18", j.PostedAt)
	}
	if j.ApplicationDeadline == nil || !j.ApplicationDeadline.Equal(time.Date(2099, 7, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("ApplicationDeadline = %v, want 2099-07-02", j.ApplicationDeadline)
	}
}

func TestMyCareersFutureOverseasLocation(t *testing.T) {
	jobs, _ := crawlMCF(&mcfFake{pages: map[int]string{0: `{"results":[
{"uuid":"abc","title":"Role","description":"<p>x</p>","postedCompany":{"name":"Acme"},"address":{"isOverseas":true,"overseasCountry":"Malaysia"},"metadata":{"newPostingDate":"2026-06-18"}}
],"total":1}`}})
	if len(jobs) != 1 || jobs[0].Location != "Malaysia" || jobs[0].ApplicationDeadline != nil {
		t.Fatalf("got %+v, want one posting in Malaysia with no deadline", jobs)
	}
}

// Pages overlap as postings are published, and a page may name a posting without its employer or
// title. That cannot be stored, but a row stored before must be refreshed, or the source's close would
// take it.
func TestMyCareersFutureEmitsEachPostingOnce(t *testing.T) {
	newest := mcfPostings(0, 100)
	newest[20].PostedCompany.Name, newest[21].Title = "", " "
	newest[99].PostedCompany.Name = ""
	jobs, err := crawlMCF(&mcfFake{pages: map[int]string{
		0: mcfListing(t, 253, newest),
		1: mcfListing(t, 253, mcfPostings(98, 198)),
		2: mcfListing(t, 253, append(mcfPostings(198, 250), mcfPosting{Title: "No identity"})),
	}})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	stored := map[string]bool{}
	var deferred []string
	for _, j := range jobs {
		if j.Deferred {
			deferred = append(deferred, j.ExternalID+" "+j.URL)
		} else {
			stored[j.ExternalID] = true
		}
	}
	if len(jobs) != 250 || len(stored) != 248 || !stored["u99"] {
		t.Errorf("emitted %d jobs, %d of them postings to store, want 250 and 248, u99 among them", len(jobs), len(stored))
	}
	slices.Sort(deferred)
	if want := []string{"u20 https://www.mycareersfuture.gov.sg/job/u20", "u21 https://www.mycareersfuture.gov.sg/job/u21"}; !slices.Equal(deferred, want) {
		t.Errorf("deferred %v, want %v", deferred, want)
	}
}

// The portal cuts off a walk of over 40 pages a minute, however many readers share it.
func TestMyCareersFuturePacesTheWalk(t *testing.T) {
	g, ok := NewMyCareersFuture(&mcfFake{}).(mycareersfuture).http.(rateLimitedJSONGetter)
	if !ok {
		t.Fatal("the adapter reads the portal without a pace")
	}
	if l, ok := g.limiter.(*rate.Limiter); !ok || l.Limit()*60 > 36 || l.Burst() != 1 {
		t.Errorf("limiter = %+v, want at most 36 pages a minute, one by one", g.limiter)
	}
}

// mcfBusyPortal serves the first page, and no other until three are asked for at once.
type mcfBusyPortal struct {
	*mcfFake
	waiting atomic.Int32
	three   chan struct{}
}

func (p *mcfBusyPortal) GetJSON(ctx context.Context, raw string, v any) error {
	if strings.Contains(raw, "page=0&") {
		return p.mcfFake.GetJSON(ctx, raw, v)
	}
	if p.waiting.Add(1) == 3 {
		close(p.three)
	}
	select {
	case <-p.three:
		return p.mcfFake.GetJSON(ctx, raw, v)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// The portal can take longer over a page than the pace, so a walk of one page at a time would not
// end in time.
func TestMyCareersFutureReadsPagesSideBySide(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p := &mcfBusyPortal{mcfFake: mcfPortal(t, 330), three: make(chan struct{})}
	if jobs, err := (mycareersfuture{http: p}).Fetch(ctx, CompanyEntry{}); err != nil || len(jobs) != 330 {
		t.Fatalf("got %d jobs, err %v; want all 330", len(jobs), err)
	}
}

// The portal keeps what it answered to the walk before.
func TestMyCareersFutureReadsTheListingAnew(t *testing.T) {
	f := mcfPortal(t, 130)
	if _, err := crawlMCF(f); err != nil {
		t.Fatal(err)
	}
	f.pages = mcfPortal(t, 140).pages
	if jobs, err := crawlMCF(f); err != nil || len(jobs) != 140 {
		t.Errorf("the second walk: got %d jobs, err %v; want the 140 listed by then", len(jobs), err)
	}
}

// Postings published during the walk push the oldest ones on. The walk follows those, and answers for
// what was listed when it began.
func TestMyCareersFutureFollowsAGrowingListing(t *testing.T) {
	f := mcfPortal(t, 1200)
	for n := range 9 { // read before the newest 200 came
		f.pages[n] = mcfListing(t, 1000, mcfPostings(100*n+200, 100*n+300))
	}
	if jobs, err := crawlMCF(f); err != nil || len(jobs) != 1000 {
		t.Errorf("200 came before the tenth page: got %d jobs, err %v; want the 1000 listed at first", len(jobs), err)
	}
	f = mcfPortal(t, 201)
	f.pages[0] = mcfListing(t, 200, mcfPostings(1, 101))
	if jobs, err := crawlMCF(f); err != nil || len(jobs) != 200 {
		t.Errorf("one came and left one for the page past the end: got %d jobs, err %v; want the 200 listed before it", len(jobs), err)
	}
}

// The portal refuses a deep page for a while and then serves it, so a refusal is asked again. A page
// that holds less than its own total leaves for it is refused as well.
func TestMyCareersFutureRetriesARefusedPage(t *testing.T) {
	for name, refusal := range map[string]string{
		"a 503":         "",
		"no listing":    `{}`,
		"an empty page": mcfListing(t, 130, nil),
		"a short page":  mcfListing(t, 130, mcfPostings(100, 129)),
	} {
		f := mcfPortal(t, 130)
		f.refusals, f.refusal = map[int]int{1: mcfMaxRetries}, refusal
		if jobs, err := crawlMCF(f); err != nil || len(jobs) != 130 {
			t.Errorf("%s: got %d jobs, err %v; want all 130 once page 1 is served", name, len(jobs), err)
		}
	}
}

// Postings taken down during the walk move the rest up, past the page being read.
func TestMyCareersFutureMayMissAFew(t *testing.T) {
	f := mcfPortal(t, 6000)
	f.pages[10], f.pages[20] = mcfListing(t, 6000, mcfPostings(940, 1040)), mcfListing(t, 6000, mcfPostings(1940, 2040))
	if jobs, err := crawlMCF(f); err != nil || len(jobs) != 5880 {
		t.Fatalf("got %d jobs, err %v; want the 5880 of 6000 that were listed", len(jobs), err)
	}
}

// The source is swept by source, so a walk that misses part of the listing must fail. What it read
// is emitted all the same: the pipeline saves it as it arrives. At 6,000 postings one page is under
// the tolerance on the total, so only its own check can catch it.
func TestMyCareersFutureFailsOnAnIncompleteListing(t *testing.T) {
	for name, tt := range map[string]struct {
		total   int
		spoil   func(pages map[int]string)
		atLeast int
	}{
		"the first page stays refused":  {250, func(p map[int]string) { delete(p, 0) }, 0},
		"a later page stays refused":    {250, func(p map[int]string) { delete(p, 1) }, 100},
		"a page answers short":          {6000, func(p map[int]string) { p[30] = mcfListing(t, 6000, mcfPostings(3000, 3099)) }, 2800},
		"the last page answers empty":   {6000, func(p map[int]string) { p[59] = mcfListing(t, 6000, nil) }, 5700},
		"the last page holds no answer": {6000, func(p map[int]string) { p[59] = `{}` }, 5700},
		"a page states a tiny listing":  {6000, func(p map[int]string) { p[58] = `{"results":[],"total":1}` }, 5600},
		"over 2% is repeats": {6000, func(p map[int]string) {
			p[10], p[20] = mcfListing(t, 6000, mcfPostings(940, 1040)), mcfListing(t, 6000, mcfPostings(1939, 2039))
		}, 5879},
		"a later page states many more": {100, func(p map[int]string) { p[1] = mcfListing(t, 6000, mcfPostings(100, 200)) }, 200},
		"no posting names its employer": {100, func(p map[int]string) { p[0] = strings.ReplaceAll(p[0], "Acme", "") }, 0},
		"nothing is listed":             {0, func(p map[int]string) { p[0] = mcfListing(t, 0, nil) }, 0},
	} {
		f := mcfPortal(t, tt.total)
		tt.spoil(f.pages)
		jobs, err := crawlMCF(f)
		if err == nil {
			t.Errorf("%s: want an error", name)
		}
		if len(jobs) < tt.atLeast {
			t.Errorf("%s: emitted %d postings, want the %d read", name, len(jobs), tt.atLeast)
		}
	}
}

// A walk cut by the end of the run says so, or the pipeline would count the portal as failed.
func TestMyCareersFutureStopsWithTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := mycareersfuture{http: mcfPortal(t, 10000)}
	if err := s.FetchStream(ctx, CompanyEntry{}, func(Job) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Errorf("cut while pages wait to be saved: err = %v, want the run's own end", err)
	}
	s = mycareersfuture{http: &mcfFake{refusals: map[int]int{}}, retryBase: time.Hour}
	if _, err := s.Fetch(ctx, CompanyEntry{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cut while a page is refused: err = %v, want the run's own end", err)
	}
}

// The stated range is read in SGD over its own period; a type we do not recognise drops
// the salary rather than publishing it against a guessed period.
func TestMyCareersFutureReadsTheStatedSalary(t *testing.T) {
	jobs, _ := crawlMCF(&mcfFake{pages: map[int]string{0: `{"results":[
{"uuid":"a","title":"Role","postedCompany":{"name":"Acme"},"salary":{"minimum":3500,"maximum":5500,"type":{"id":4,"salaryType":"Monthly"}}},
{"uuid":"b","title":"Role","postedCompany":{"name":"Acme"},"salary":{"minimum":3500,"maximum":5500,"type":{"id":9,"salaryType":"Fortnightly"}}}
],"total":2}`}})
	if len(jobs) != 2 {
		t.Fatalf("Fetch = %d jobs, want 2", len(jobs))
	}
	if r := jobs[0]; r.SalaryMin == nil || *r.SalaryMin != 3500 || r.SalaryMax == nil || *r.SalaryMax != 5500 ||
		r.SalaryCurrency != "SGD" || r.SalaryPeriod != "month" {
		t.Errorf("monthly = %v-%v %q/%q, want 3500-5500 SGD/month", r.SalaryMin, r.SalaryMax, r.SalaryCurrency, r.SalaryPeriod)
	}
	if r := jobs[1]; r.SalaryMin != nil || r.SalaryMax != nil || r.SalaryPeriod != "" {
		t.Errorf("unknown type = %v-%v %q, want no salary", r.SalaryMin, r.SalaryMax, r.SalaryPeriod)
	}
}
