package aggregators

import (
	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// adzunaHTTP is a paging-aware test JSONGetter, mirroring echojobsHTTP: it serves pages[i] for a
// request whose URL path ends in /search/<i+1> (Adzuna encodes the page number in the path, not a
// query param) and records every URL requested so a test can assert credentials and routing.
type adzunaHTTP struct {
	pages    []string
	failPage int // 0 = never fail
	gotURLs  []string
}

func (f *adzunaHTTP) GetJSON(_ context.Context, u string, v any) error {
	f.gotURLs = append(f.gotURLs, u)
	parsed, err := url.Parse(u)
	if err != nil {
		return err
	}
	page, _ := strconv.Atoi(path.Base(parsed.Path))
	if f.failPage != 0 && page == f.failPage {
		return errors.New("adzunaHTTP: boom")
	}
	if page < 1 || page > len(f.pages) {
		return fmt.Errorf("adzunaHTTP: no page %d", page)
	}
	return json.Unmarshal([]byte(f.pages[page-1]), v)
}

func adzunaJobJSON(id, title string) string {
	return fmt.Sprintf(`{
		"id":%q,"title":%q,"description":"Great role.","created":"2026-08-07T13:10:31Z",
		"redirect_url":"https://www.adzuna.co.uk/jobs/land/ad/%s",
		"company":{"display_name":"Acme"},
		"location":{"display_name":"Leeds, West Yorkshire"}
	}`, id, title, id)
}

func adzunaPageJSON(jobs string) string {
	return fmt.Sprintf(`{"count":999,"results":[%s]}`, jobs)
}

func TestAdzunaFetchMapsFields(t *testing.T) {
	http := &adzunaHTTP{pages: []string{
		adzunaPageJSON(adzunaJobJSON("111", "Backend Engineer")),
		adzunaPageJSON(""),
	}}
	adz := adzuna{http: http, appID: "id1", appKey: "key1"}

	jobs, err := adz.Fetch(context.Background(), kit.CompanyEntry{Region: "gb", Board: "it-jobs"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs))
	}
	job := jobs[0]
	if job.ExternalID != "111" || job.Title != "Backend Engineer" || job.Company != "Acme" {
		t.Fatalf("identity mismatch: %+v", job)
	}
	if job.URL != "https://www.adzuna.co.uk/jobs/land/ad/111" {
		t.Fatalf("URL: %q", job.URL)
	}
	if job.Location != "Leeds, West Yorkshire" {
		t.Fatalf("Location: %q", job.Location)
	}
	if job.PostedAt == nil {
		t.Fatalf("PostedAt not parsed")
	}
	if job.Description != "Great role." {
		t.Fatalf("Description: %q", job.Description)
	}
}

// Adzuna emits id as a JSON string for most postings but as a bare JSON number for some
// (observed live 2026-08-08, gb/it-jobs page 7) — an upstream inconsistency, not a documented
// alternate shape. A page hitting it must not fail the whole page's decode.
func TestAdzunaFetchAcceptsNumericID(t *testing.T) {
	numericIDJob := `{
		"id":123456789,"title":"Backend Engineer","description":"Great role.",
		"created":"2026-08-07T13:10:31Z",
		"redirect_url":"https://www.adzuna.co.uk/jobs/land/ad/123456789",
		"company":{"display_name":"Acme"},"location":{"display_name":"Leeds, West Yorkshire"}
	}`
	http := &adzunaHTTP{pages: []string{adzunaPageJSON(numericIDJob), adzunaPageJSON("")}}

	jobs, err := (adzuna{http: http, appID: "id", appKey: "key"}).Fetch(context.Background(), kit.CompanyEntry{Region: "gb", Board: "it-jobs"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "123456789" {
		t.Fatalf("want ExternalID \"123456789\", got %+v", jobs)
	}
}

// The credential and the board's country/category must reach the request.
func TestAdzunaFetchRequestsCorrectURL(t *testing.T) {
	http := &adzunaHTTP{pages: []string{adzunaPageJSON("")}}
	adz := adzuna{http: http, appID: "myid", appKey: "mykey"}

	if _, err := adz.Fetch(context.Background(), kit.CompanyEntry{Region: "us", Board: "it-jobs"}); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(http.gotURLs) != 1 {
		t.Fatalf("want 1 request, got %d", len(http.gotURLs))
	}
	got := http.gotURLs[0]
	for _, want := range []string{
		"/jobs/us/search/1", "app_id=myid", "app_key=mykey", "category=it-jobs",
		// Without an explicit order Adzuna answers in relevance order, which is stable
		// between runs: measured live on 2026-09-06, the first result of this very request
		// was published 2026-02-10. The ordering is what makes a bounded crawl read what has
		// been published since rather than the same slice every run.
		"sort_by=date",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("request URL %q missing %q", got, want)
		}
	}
	// The freshness window is compared as a PARSED value, not as a substring: substring
	// matching would accept max_days_old=20 for max_days_old=2, and an order-of-magnitude
	// widening is exactly the regression that would look fine and quietly re-admit the
	// stale inventory this change exists to stop fetching.
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", got, err)
	}
	if v := parsed.Query().Get("max_days_old"); v != strconv.Itoa(adzunaMaxDaysOld) {
		t.Fatalf("max_days_old = %q, want %q", v, strconv.Itoa(adzunaMaxDaysOld))
	}
}

// A recent run sends its own window as max_days_old; a full run still sends the constant.
func TestAdzunaFetchRecentSendsTheRunWindow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		window time.Duration
		want   string
	}{
		{"three days", 72 * time.Hour, "3"},
		{"one day", 24 * time.Hour, "1"},
		{"below a day rounds up to one", time.Hour, "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			http := &adzunaHTTP{pages: []string{adzunaPageJSON("")}}
			adz := adzuna{http: http, appID: "id", appKey: "key"}
			if _, err := adz.FetchRecent(context.Background(), kit.CompanyEntry{Region: "gb", Board: "it-jobs"}, tc.window); err != nil {
				t.Fatalf("FetchRecent: %v", err)
			}
			parsed, err := url.Parse(http.gotURLs[0])
			if err != nil {
				t.Fatal(err)
			}
			if v := parsed.Query().Get("max_days_old"); v != tc.want {
				t.Fatalf("max_days_old = %q, want %q", v, tc.want)
			}
		})
	}
}

// A board whose freshness window holds less than the page budget could carry stops at the
// empty page and leaves the rest of its budget unspent. This is the behaviour max_days_old
// exists for: the request budget is shared across boards and a day's runs, so a quiet board
// walking its full 15 pages spends requests a busy board then cannot have.
func TestAdzunaFetchStopsWhenTheWindowRunsOut(t *testing.T) {
	http := &adzunaHTTP{pages: []string{
		adzunaPageJSON(adzunaJobJSON("1", "A")),
		adzunaPageJSON(""),
	}}

	jobs, err := (adzuna{http: http, appID: "id", appKey: "key"}).Fetch(context.Background(), kit.CompanyEntry{Region: "au", Board: "it-jobs"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs))
	}
	// Two requests, not adzunaMaxPages: the empty second page ends the board.
	if len(http.gotURLs) != 2 {
		t.Fatalf("want the crawl to stop after the empty page (2 requests), got %d", len(http.gotURLs))
	}
}

// The page budget is one leg of a request budget the platform's terms bound, so it is worth
// an assertion of its own: a silent bump here is spent against a ceiling nothing else in the
// process checks.
//
// Adzuna's free tier states FOUR limits — 25/min, 250/day, 1000/week, 2500/month — and they
// do not agree with each other: 250/day is 7500/month, three times the monthly figure. The
// monthly one therefore binds at ~83 requests/day, and this crawl is deliberately NOT sized
// to it. The decision, recorded so it is not mistaken for an oversight: 240/day is a 5.8x
// reduction on the ~14,000/month the hourly crawl was spending, and sizing to 2500/month
// instead would cut INTAKE below what the wasteful crawl manages today (~4,000 postings/day
// against ~6,300), for the catalogue's largest source. Adzuna's own terms invite the fix —
// "higher limits are available upon request for publishing use cases" — and that request is
// the task that closes this gap.
//
// So the daily ceiling is asserted, and the weekly/monthly overage is measured rather than
// asserted: the numbers move in the log if someone raises the budget, instead of a green
// test implying the terms are met.
func TestAdzunaPageBudgetStaysWithinTheDailyCeiling(t *testing.T) {
	const (
		boards         = 4    // us, gb, de, au — every active adzuna board is category it-jobs
		runsPerDay     = 4    // freehire-ops' provision/host2/systemd/freehire-ingest@adzuna.timer, Persistent=false
		dailyCeiling   = 250  // Adzuna's stated terms
		weeklyCeiling  = 1000 // ditto
		monthlyCeiling = 2500 // ditto — the one this crawl knowingly exceeds
	)
	perDay := boards * adzunaMaxPages * runsPerDay
	if perDay > dailyCeiling {
		t.Fatalf("crawl budget is %d requests/day, over Adzuna's stated ceiling of %d", perDay, dailyCeiling)
	}
	t.Logf("adzuna budget: %d/day (ceiling %d), %d/week (ceiling %d, %.1fx), %d/month (ceiling %d, %.1fx) — the weekly and monthly overage is deliberate, pending a higher-limit request",
		perDay, dailyCeiling,
		perDay*7, weeklyCeiling, float64(perDay*7)/weeklyCeiling,
		perDay*30, monthlyCeiling, float64(perDay*30)/monthlyCeiling)
}

// A blank country or category is refused rather than crawled (an empty country would 404, an
// empty category would fetch Adzuna's whole unfiltered country feed).
func TestAdzunaFetchRejectsBlankBoard(t *testing.T) {
	adz := adzuna{http: &adzunaHTTP{}, appID: "id", appKey: "key"}
	if _, err := adz.Fetch(context.Background(), kit.CompanyEntry{Region: "", Board: "it-jobs"}); err == nil {
		t.Fatal("want error on blank country")
	}
	if _, err := adz.Fetch(context.Background(), kit.CompanyEntry{Region: "gb", Board: ""}); err == nil {
		t.Fatal("want error on blank category")
	}
}

// A failed first page is a board-level error.
func TestAdzunaFetchFirstPageFailure(t *testing.T) {
	http := &adzunaHTTP{failPage: 1, pages: []string{adzunaPageJSON("")}}
	if _, err := (adzuna{http: http, appID: "id", appKey: "key"}).Fetch(context.Background(), kit.CompanyEntry{Region: "gb", Board: "it-jobs"}); err == nil {
		t.Fatal("want error on first-page failure")
	}
}

// A later page failing ends the walk with what was gathered so far.
func TestAdzunaFetchLaterPageFailureReturnsPartial(t *testing.T) {
	http := &adzunaHTTP{
		pages:    []string{adzunaPageJSON(adzunaJobJSON("1", "A")), adzunaPageJSON(adzunaJobJSON("2", "B"))},
		failPage: 2,
	}
	jobs, err := (adzuna{http: http, appID: "id", appKey: "key"}).Fetch(context.Background(), kit.CompanyEntry{Region: "gb", Board: "it-jobs"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "1" {
		t.Fatalf("want partial result [job 1], got %+v", jobs)
	}
}
