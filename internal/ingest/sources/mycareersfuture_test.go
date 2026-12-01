package sources

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestMyCareersFutureProvider(t *testing.T) {
	if got := NewMyCareersFuture(nil).Provider(); got != "mycareersfuture" {
		t.Errorf("Provider() = %q, want mycareersfuture", got)
	}
}

func TestMyCareersFutureIsBoardlessAggregator(t *testing.T) {
	s := NewMyCareersFuture(nil)
	if _, ok := s.(boardless); !ok {
		t.Error("mycareersfuture should implement the boardless marker")
	}
	if _, ok := s.(aggregator); !ok {
		t.Error("mycareersfuture should implement the aggregator marker")
	}
}

func TestMyCareersFutureRegisteredAndFilterable(t *testing.T) {
	if _, ok := All(nil)["mycareersfuture"]; !ok {
		t.Error("All() should register provider mycareersfuture")
	}
	if !slices.Contains(FilterableProviders(), "mycareersfuture") {
		t.Error("FilterableProviders() should include mycareersfuture")
	}
}

func TestMyCareersFutureFetchMapsAndPaginationStops(t *testing.T) {
	// One result (< page size) ends pagination after the first page.
	page := `{"results":[
{"uuid":"7386f4f23f6bab00d906bb9e0f33e4b4","title":"Software Engineer","description":"<p>Build &amp; ship.</p>","postedCompany":{"name":"Royal Org Pte Ltd"},"address":{"isOverseas":false},"metadata":{"newPostingDate":"2026-06-18"}},
{"uuid":"","title":"NoID","postedCompany":{"name":"x"}}
],"total":2}`
	fake := (&routedHTTP{}).route("/v2/jobs", page)
	jobs, err := NewMyCareersFuture(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1 (empty-uuid dropped)", len(jobs))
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
	if !strings.Contains(j.Description, "Build") {
		t.Errorf("Description = %q", j.Description)
	}
	if j.PostedAt == nil || !j.PostedAt.Equal(time.Date(2026, 6, 18, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("PostedAt = %v, want 2026-06-18", j.PostedAt)
	}
}

func TestMyCareersFutureOverseasLocation(t *testing.T) {
	page := `{"results":[
{"uuid":"abc","title":"Role","description":"<p>x</p>","postedCompany":{"name":"Acme"},"address":{"isOverseas":true,"overseasCountry":"Malaysia"},"metadata":{"newPostingDate":"2026-06-18"}}
],"total":1}`
	fake := (&routedHTTP{}).route("/v2/jobs", page)
	jobs, _ := NewMyCareersFuture(fake).Fetch(context.Background(), CompanyEntry{})
	if len(jobs) != 1 || jobs[0].Location != "Malaysia" {
		t.Fatalf("Location = %q, want Malaysia (overseas)", jobs[0].Location)
	}
}

func TestMyCareersFutureFetchEmitsEachUsableUUIDOnce(t *testing.T) {
	posting := func(id, title, company string) mcfPosting {
		p := mcfPosting{UUID: id, Title: title}
		p.PostedCompany.Name = company
		return p
	}
	pageJSON := func(rows []mcfPosting) string {
		t.Helper()
		body, err := json.Marshal(map[string]any{"results": rows})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	first := posting("a", "First title", "Acme")
	page0 := make([]mcfPosting, mcfPageSize)
	page1 := make([]mcfPosting, mcfPageSize)
	for i := range page0 {
		page0[i], page1[i] = first, first
	}
	page0[mcfPageSize-2] = posting("b", "Unusable company", "")
	page0[mcfPageSize-1] = posting("c", "Another posting", "Acme")
	fake := (&routedHTTP{}).
		route("page=0", pageJSON(page0)).
		route("page=1", pageJSON(page1)).
		route("page=2", pageJSON([]mcfPosting{
			posting("b", "Now usable", "Acme"),
			posting("a", "Later title", "Acme"),
			posting("", "No identity", "Acme"),
		}))

	jobs, err := NewMyCareersFuture(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want three distinct usable postings across all pages", len(jobs))
	}
	for i, wantID := range []string{"a", "c", "b"} {
		if jobs[i].ExternalID != wantID {
			t.Errorf("jobs[%d].ExternalID = %q, want %q", i, jobs[i].ExternalID, wantID)
		}
	}
	if jobs[0].Title != first.Title {
		t.Errorf("first posting title = %q, want %q", jobs[0].Title, first.Title)
	}
}

// TestMyCareersFuturePartialOnPageError verifies that a later-page failure (e.g. the gov
// API rate-limiting a long sweep) keeps the jobs gathered so far instead of discarding the
// whole crawl, and is not surfaced as an error.
func TestMyCareersFuturePartialOnPageError(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"results":[`)
	for i := 0; i < mcfPageSize; i++ { // a full page → adapter continues to page 1
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"uuid":"u%d","title":"Role %d","description":"<p>x</p>","postedCompany":{"name":"Acme"},"address":{},"metadata":{"newPostingDate":"2026-06-18"}}`, i, i)
	}
	b.WriteString(`]}`)
	// Route only page=0; page=1 has no route → GetJSON errors → adapter breaks with partials.
	fake := (&routedHTTP{}).route("page=0", b.String())

	jobs, err := NewMyCareersFuture(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch should not error on a later-page failure: %v", err)
	}
	if len(jobs) != mcfPageSize {
		t.Fatalf("got %d jobs, want %d (page 0 kept, page 1 failure tolerated)", len(jobs), mcfPageSize)
	}
}

// TestMyCareersFutureFirstPageErrorFails verifies a page-0 failure is still a hard error
// (a genuinely dead board, not a mid-sweep rate-limit).
func TestMyCareersFutureFirstPageErrorFails(t *testing.T) {
	fake := &routedHTTP{} // no routes → page 0 errors
	if _, err := NewMyCareersFuture(fake).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("Fetch should error when the very first page fails")
	}
}

// The stated range is read in SGD over its own period; a type we do not recognise drops
// the salary rather than publishing it against a guessed period.
func TestMyCareersFutureReadsTheStatedSalary(t *testing.T) {
	page := `{"results":[
{"uuid":"a","title":"Role","postedCompany":{"name":"Acme"},"salary":{"minimum":3500,"maximum":5500,"type":{"id":4,"salaryType":"Monthly"}}},
{"uuid":"b","title":"Role","postedCompany":{"name":"Acme"},"salary":{"minimum":3500,"maximum":5500,"type":{"id":9,"salaryType":"Fortnightly"}}}
],"total":2}`
	fake := (&routedHTTP{}).route("/v2/jobs", page)
	jobs, _ := NewMyCareersFuture(fake).Fetch(context.Background(), CompanyEntry{})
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
