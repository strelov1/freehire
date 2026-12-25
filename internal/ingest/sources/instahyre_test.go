package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// instahyreFake serves the real fixtures (fetched 2026-10-25: three rows of the large-company
// search, and the Roku posting's page trimmed to its JobPosting). A page with no fixture fails as
// a refused read would; searches maps an offset to a response. It answers only the search's live
// address (moved 2026-12-11), spelled out rather than read from the adapter's constant.
type instahyreFake struct {
	searches map[string]string
	pageErr  error
	// searchErr maps an offset to the error its search answers with; failFor, when it holds the
	// offset, limits that error to the first so many asks, after which the page is served.
	searchErr map[string]error
	failFor   map[string]int

	mu      sync.Mutex
	asked   []url.Values
	askedAt map[string]int // searches asked, by offset
	pages   []string
}

func (f *instahyreFake) GetJSON(_ context.Context, u string, v any) error {
	rest, ok := strings.CutPrefix(u, "https://www.instahyre.com/api/v1/candidate_opportunities/job_search?")
	if !ok {
		return fmt.Errorf("instahyreFake: no route for %s", u)
	}
	q, err := url.ParseQuery(rest)
	if err != nil {
		return err
	}
	offset := q.Get("offset")
	f.mu.Lock()
	f.asked = append(f.asked, q)
	if f.askedAt == nil {
		f.askedAt = map[string]int{}
	}
	f.askedAt[offset]++
	n := f.askedAt[offset]
	f.mu.Unlock()
	if err := f.searchErr[offset]; err != nil {
		if limit, ok := f.failFor[offset]; !ok || n <= limit {
			return err
		}
	}
	raw, ok := f.searches[offset]
	if !ok {
		return fmt.Errorf("instahyreFake: no search at offset %s", offset)
	}
	return json.Unmarshal([]byte(raw), v)
}

// instahyreNoWait is the adapter asking a failed search page again at once.
func instahyreNoWait(f *instahyreFake) instahyre {
	s := NewInstahyre(f, f).(instahyre)
	s.retryWait = 0
	return s
}

func (f *instahyreFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.pages = append(f.pages, u)
	f.mu.Unlock()
	if f.pageErr != nil {
		return nil, f.pageErr
	}
	if !strings.HasPrefix(u, instahyreBase+"/job-447488-") {
		return nil, &StatusError{Method: "GET", Code: 403, URL: u}
	}
	raw, err := os.ReadFile("testdata/instahyre/detail_447488.html")
	if err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(string(raw)))
}

func instahyreSearchFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/instahyre/search.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestInstahyreFetchReadsNewPostingsFromTheirPages(t *testing.T) {
	f := &instahyreFake{searches: map[string]string{"0": instahyreSearchFixture(t)}}
	jobs, err := NewInstahyre(f, f).(HydratingSource).FetchNew(context.Background(), CompanyEntry{Board: "2"},
		func(id string) bool { return id == "331759" })
	if err != nil {
		t.Fatal(err)
	}
	if q := f.asked[0]; q.Get("company_size") != "2" || q.Get("limit") != "35" || q.Get("offset") != "0" {
		t.Errorf("search query = %v", q)
	}
	// 331759 is stored: no page. 447892's page fails and is deferred; 447488's is read.
	if len(f.pages) != 2 {
		t.Errorf("read %d pages, want 2: %v", len(f.pages), f.pages)
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	if len(jobs) != 2 || !byID["331759"].SeenRefresh {
		t.Fatalf("jobs = %+v, want the stored posting refreshed and one hydrated", jobs)
	}
	if _, ok := byID["447892"]; ok {
		t.Error("a posting whose page failed was stored body-less")
	}
	j := byID["447488"]
	if j.Title != "Sr. Manager - Software Engineering" || j.Company != "Roku" || j.Location != "Bangalore" {
		t.Errorf("title/company/location = %q / %q / %q", j.Title, j.Company, j.Location)
	}
	if j.URL != "https://www.instahyre.com/job-447488-sr-manager-software-engineering-at-roku-bangalore/" {
		t.Errorf("url = %q", j.URL)
	}
	if j.EmploymentType != "full_time" || j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-10-20" {
		t.Errorf("employment %q posted %v", j.EmploymentType, j.PostedAt)
	}
	if j.Description == "" || strings.Contains(j.Description, "<body>") {
		t.Errorf("description = %.120q", j.Description)
	}
	if !slices.Equal(j.FallbackCountries, []string{"in"}) {
		t.Errorf("fallback countries = %v", j.FallbackCountries)
	}
}

func TestInstahyreFailsWhenNoPageAnswers(t *testing.T) {
	f := &instahyreFake{searches: map[string]string{"0": instahyreSearchFixture(t)}, pageErr: errors.New("challenge")}
	if _, err := NewInstahyre(f, f).Fetch(context.Background(), CompanyEntry{Board: "2"}); err == nil {
		t.Fatal("a crawl whose every page failed reported success")
	}
}

func TestInstahyreGateSkipsTheRead(t *testing.T) {
	f := &instahyreFake{searches: map[string]string{"0": instahyreSearchFixture(t)}}
	gate := DetailGate{Covered: func(cs []string) map[string]bool {
		return map[string]bool{"Roku": true, "FourKites": true, "Kotak811": true}
	}}
	jobs, err := NewInstahyre(f, f).(CoverageGated).FetchNewGated(context.Background(), CompanyEntry{Board: "2"}, func(string) bool { return false }, gate)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.pages) != 0 || len(jobs) != 3 {
		t.Errorf("read %d pages and yielded %d jobs, want 0 and 3", len(f.pages), len(jobs))
	}
}

// instahyrePage is a search page of n rows with ids from `from`, in a bucket of total postings;
// sourced marks them as Instahyre's copies of careers-site postings.
func instahyrePage(from, n, total int, sourced bool) string {
	var rows []map[string]any
	for i := range n {
		id := from + i
		rows = append(rows, map[string]any{"id": id, "title": "SDE", "locations": "Pune",
			"public_url": fmt.Sprintf("%s/job-%d-sde-at-acme-pune/", instahyreBase, id),
			"is_sourced": sourced,
			"employer":   map[string]any{"company_name": "Acme"}})
	}
	out, _ := json.Marshal(map[string]any{"meta": map[string]any{"total_count": total}, "objects": rows})
	return string(out)
}

func TestInstahyreWalksTheBucketToItsTotal(t *testing.T) {
	f := &instahyreFake{searches: map[string]string{"0": instahyrePage(1, 35, 40, false), "35": instahyrePage(36, 5, 40, false)}}
	jobs, err := NewInstahyre(f, f).(HydratingSource).FetchNew(context.Background(), CompanyEntry{Board: "1"}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.asked) != 2 || len(jobs) != 40 {
		t.Errorf("asked %d pages and got %d jobs, want 2 and 40", len(f.asked), len(jobs))
	}
}

// A page of nothing but copies neither yields them nor ends the walk: the employers' own postings
// after it are still read.
func TestInstahyreDropsCopiesAndWalksPastThem(t *testing.T) {
	f := &instahyreFake{searches: map[string]string{"0": instahyrePage(1, 35, 40, true), "35": instahyrePage(36, 5, 40, false)}}
	own := map[string]bool{"36": true, "37": true, "38": true, "39": true, "40": true}
	jobs, err := NewInstahyre(f, f).(HydratingSource).FetchNew(context.Background(), CompanyEntry{Board: "2"}, func(id string) bool { return own[id] })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.asked) != 2 || len(f.pages) != 0 {
		t.Errorf("asked %d search pages and read %d posting pages, want 2 and 0", len(f.asked), len(f.pages))
	}
	var ids []string
	for _, j := range jobs {
		ids = append(ids, j.ExternalID)
	}
	if want := []string{"36", "37", "38", "39", "40"}; !slices.Equal(ids, want) {
		t.Errorf("yielded %v, want only the employers' own %v", ids, want)
	}
}

// The search's limiter refusing a later page ahead of the run's deadline must reach the pipeline
// intact and at once: it reads that text as the run running out, an interruption rather than a
// board failure, and another ask would only wait for the deadline.
func TestInstahyreLaterPageRefusedForTheDeadlineFailsTheCrawl(t *testing.T) {
	f := &instahyreFake{
		searches:  map[string]string{"0": instahyrePage(1, 35, 70, false)},
		searchErr: map[string]error{"35": errors.New("rate: Wait(n=1) would exceed context deadline")},
	}
	jobs, err := instahyreNoWait(f).FetchNew(context.Background(), CompanyEntry{Board: "1"}, func(string) bool { return true })
	if err == nil || !limiterRefused(err) {
		t.Fatalf("got %d jobs and error %v, want the limiter's refusal", len(jobs), err)
	}
	if f.askedAt["35"] != 1 {
		t.Errorf("asked the refused page %d times, want once", f.askedAt["35"])
	}
}

// A search page that fails for a while (the search's 503s of 2026-12-17), or gets no answer, is
// asked again until it is served, and the walk goes on to the bucket's end.
func TestInstahyreAsksAFailedSearchPageAgain(t *testing.T) {
	for name, failure := range map[string]error{
		"server error": &StatusError{Method: "GET", Code: 503, URL: "search"},
		"no answer":    errors.New("read tcp: connection reset by peer"),
	} {
		t.Run(name, func(t *testing.T) {
			f := &instahyreFake{
				searches:  map[string]string{"0": instahyrePage(1, 35, 40, false), "35": instahyrePage(36, 5, 40, false)},
				searchErr: map[string]error{"35": failure},
				failFor:   map[string]int{"35": 3},
			}
			jobs, err := instahyreNoWait(f).FetchNew(context.Background(), CompanyEntry{Board: "1"}, func(string) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			if f.askedAt["35"] != 4 || len(jobs) != 40 {
				t.Errorf("asked offset 35 %d times and got %d jobs, want 4 and 40", f.askedAt["35"], len(jobs))
			}
		})
	}
}

// A refusal, a bot-wall challenge (even one served as a 5xx) and a cancelled run are final: the
// shared client already waited out the throttle's Retry-After, and waiting clears neither of the
// others.
func TestInstahyreDoesNotAskARefusedPageAgain(t *testing.T) {
	for name, final := range map[string]error{
		"throttled":            &StatusError{Method: "GET", Code: 429, URL: "search"},
		"forbidden":            &StatusError{Method: "GET", Code: 403, URL: "search"},
		"cloudflare challenge": &StatusError{Method: "GET", Code: 503, URL: "search", Challenge: true},
		"aws waf challenge":    &ChallengeError{URL: "search"},
		"cancelled":            context.Canceled,
	} {
		t.Run(name, func(t *testing.T) {
			f := &instahyreFake{searchErr: map[string]error{"0": final}}
			if _, err := instahyreNoWait(f).Fetch(context.Background(), CompanyEntry{Board: "1"}); err == nil || f.askedAt["0"] != 1 {
				t.Fatalf("asked %d times, error %v; want one ask and the error", f.askedAt["0"], err)
			}
		})
	}
}

// Near the fetch deadline a failed page is not asked again: it fails the board with its own error
// while the run still has time, rather than meeting the deadline as the run's interruption.
func TestInstahyreStopsAskingNearTheDeadline(t *testing.T) {
	f := &instahyreFake{searchErr: map[string]error{"0": &StatusError{Method: "GET", Code: 503, URL: "search"}}}
	ctx, cancel := context.WithTimeout(context.Background(), instahyreRetryHeadroom/2)
	defer cancel()
	_, err := instahyreNoWait(f).Fetch(ctx, CompanyEntry{Board: "1"})
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 503 || f.askedAt["0"] != 1 || ctx.Err() != nil {
		t.Fatalf("asked %d times, error %v, run %v; want one ask and the 503 before the deadline", f.askedAt["0"], err, ctx.Err())
	}
}

// Built the way production builds it (ApplyScraplingEgress), so the wiring that ships is pinned.
func TestInstahyrePacing(t *testing.T) {
	scraplingEnv(t)
	reg := map[string]Source{"instahyre": NewInstahyre(nil, nil)}
	if err := ApplyScraplingEgress(reg); err != nil {
		t.Fatal(err)
	}
	s := reg["instahyre"].(instahyre)
	sp, ok := s.api.(rateLimitedJSONGetter)
	if !ok {
		t.Fatalf("search getter %T is not paced", s.api)
	}
	search := sp.limiter.(*rate.Limiter)
	if search.Limit() != rate.Every(20*time.Second) || search.Burst() != 1 {
		t.Errorf("search limiter %v burst %d, want one request every 20 s", search.Limit(), search.Burst())
	}
	pp, ok := s.pages.(rateLimitedHTMLGetter)
	if !ok {
		t.Fatalf("page getter %T is not paced", s.pages)
	}
	pages := pp.limiter.(*rate.Limiter)
	if pages.Limit() != rate.Every(time.Second) || pages.Burst() != 1 {
		t.Errorf("page limiter %v burst %d, want one read a second", pages.Limit(), pages.Burst())
	}
	if c, ok := pp.inner.(*Client); !ok || !isScrapling(c) {
		t.Error("page reads bypass Scrapling")
	}
}

// A later page that still fails on its last ask fails the board as the first page does: the rows
// read would reach the sweep as the whole listing.
func TestInstahyreLaterPageFailureFailsTheCrawl(t *testing.T) {
	f := &instahyreFake{
		searches:  map[string]string{"0": instahyrePage(1, 35, 70, false)},
		searchErr: map[string]error{"35": &StatusError{Method: "GET", Code: 503, URL: "search"}},
	}
	jobs, err := instahyreNoWait(f).FetchNew(context.Background(), CompanyEntry{Board: "1"}, func(string) bool { return true })
	if err == nil || jobs != nil {
		t.Fatalf("got %d jobs and error %v, want no jobs and the error", len(jobs), err)
	}
	if f.askedAt["35"] != instahyreSearchRetries+1 {
		t.Errorf("asked the failing page %d times, want %d", f.askedAt["35"], instahyreSearchRetries+1)
	}
}

func TestInstahyreRejectsAnUnknownBucket(t *testing.T) {
	f := &instahyreFake{}
	if _, err := NewInstahyre(f, f).Fetch(context.Background(), CompanyEntry{Board: "4"}); err == nil {
		t.Fatal("an unknown company size was accepted")
	}
}

func TestInstahyreRemotePlaces(t *testing.T) {
	cases := []struct{ in, loc, mode string }{
		{"Bangalore", "Bangalore", ""},
		{"Work From Home", "Remote", "remote"},
		{"Bangalore,Hyderabad,Work From Home", "Bangalore; Hyderabad; Remote", ""},
	}
	for _, c := range cases {
		r := instahyreListing{ID: 1, Title: "SDE", Locations: c.in, PublicURL: instahyreBase + "/job-1-sde/"}
		r.Employer.CompanyName = "Acme"
		j, ok := r.toJob()
		if !ok || j.Location != c.loc || j.WorkMode != c.mode {
			t.Errorf("%q => %q/%q, want %q/%q", c.in, j.Location, j.WorkMode, c.loc, c.mode)
		}
	}
}
