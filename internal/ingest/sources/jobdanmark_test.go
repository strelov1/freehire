package sources

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// jobdanmarkHTTP is a route-aware test fake for the jobdanmarkClient roles. The list is a POST
// that paginates on the page in the URL (/api/jobsearch/search/{page}); the detail is a GetHTML
// keyed by the slug at the end of the job URL. It records the pages and detail slugs requested so
// a test can assert pagination stops at totalPages and a detail is fetched per item.
type jobdanmarkHTTP struct {
	pages      map[int]string    // POST list body keyed by page
	details    map[string]string // detail HTML keyed by slug
	failPage   map[int]bool      // a specific page's POST fails
	failDetail map[string]bool   // a specific slug's detail GET fails
	gotPages   []int
	// The adapter fans its detail fetches out across a worker pool, so this recorder is
	// written from several goroutines at once and needs the lock. The assertions read it
	// after Fetch has joined the pool, which is already ordered.
	mu         sync.Mutex
	gotDetails []string
}

var jobdanmarkPageRE = regexp.MustCompile(`/search/(\d+)`)

func (f *jobdanmarkHTTP) PostJSON(_ context.Context, url string, _ any, v any) error {
	page := 1
	if m := jobdanmarkPageRE.FindStringSubmatch(url); m != nil {
		page, _ = strconv.Atoi(m[1])
	}
	f.gotPages = append(f.gotPages, page)
	if f.failPage[page] {
		return errors.New("jobdanmarkHTTP: list boom")
	}
	raw, ok := f.pages[page]
	if !ok {
		raw = `{"items":[],"totalPages":0}`
	}
	return json.Unmarshal([]byte(raw), v)
}

func (f *jobdanmarkHTTP) GetHTML(_ context.Context, url string) (*html.Node, error) {
	slug := url[strings.LastIndex(url, "/")+1:]
	f.mu.Lock()
	f.gotDetails = append(f.gotDetails, slug)
	f.mu.Unlock()
	if f.failDetail[slug] {
		return nil, errors.New("jobdanmarkHTTP: detail boom")
	}
	raw, ok := f.details[slug]
	if !ok {
		raw = "<html></html>"
	}
	return html.Parse(strings.NewReader(raw))
}

// jobdanmarkDetailHTML wraps a JSON-LD JobPosting exactly as the live page serves it — the
// script type is HTML-entity-encoded ("application/ld&#x2B;json"), which the html parser decodes
// back to "application/ld+json" so ldJobPosting matches.
func jobdanmarkDetailHTML(datePosted, description string) string {
	ld := `{"@type":"JobPosting","datePosted":"` + datePosted + `","description":` + strconv.Quote(description) + `}`
	return `<html><head><script type="application/ld&#x2B;json">` + ld + `</script></head><body></body></html>`
}

func TestJobdanmarkFetchMapsJob(t *testing.T) {
	fake := &jobdanmarkHTTP{
		pages: map[int]string{1: `{"totalPages":1,"totalItems":1,"items":[
			{"title":"Backend Developer","companyName":"Acme A/S",
			 "companyAddress":"Storegade 25, 6261 Bredebro","url":"/job/acme-dev","publishedDate":"05-07-2026"}
		]}`},
		details: map[string]string{"acme-dev": jobdanmarkDetailHTML("2026-07-07", `<p onclick="x()">Full body here</p>`)},
	}

	jobs, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{Company: "JobiDanmark", Provider: "jobdanmark"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "acme-dev" {
		t.Errorf("ExternalID = %q, want acme-dev", j.ExternalID)
	}
	if j.URL != "https://jobdanmark.dk/job/acme-dev" {
		t.Errorf("URL = %q", j.URL)
	}
	if j.Title != "Backend Developer" || j.Company != "Acme A/S" {
		t.Errorf("Title/Company = %q / %q", j.Title, j.Company)
	}
	// Description comes from the detail JSON-LD as HTML (safe tags kept), run through
	// sanitizeHTML which drops the dangerous on* handler but preserves the text/markup.
	if !strings.Contains(j.Description, "Full body here") || strings.Contains(j.Description, "onclick") {
		t.Errorf("Description not extracted/sanitized: %q", j.Description)
	}
	// The portal omits the country from the address; the adapter appends it so the geo
	// dictionary resolves Denmark.
	if j.Location != "Storegade 25, 6261 Bredebro, Danmark" {
		t.Errorf("Location = %q", j.Location)
	}
	// The detail JSON-LD datePosted (ISO) is preferred over the list's DD-MM-YYYY.
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-07-07" {
		t.Errorf("PostedAt = %v, want 2026-07-07 from detail", j.PostedAt)
	}
	if len(fake.gotDetails) != 1 || fake.gotDetails[0] != "acme-dev" {
		t.Errorf("detail fetches = %v, want [acme-dev]", fake.gotDetails)
	}
}

// When the detail fetch fails or carries no JobPosting, the job is still emitted (the list
// already has title/company/url/date) with an empty description and the list's date.
func TestJobdanmarkFetchKeepsJobWhenDetailMissing(t *testing.T) {
	fake := &jobdanmarkHTTP{
		pages: map[int]string{1: `{"totalPages":1,"totalItems":1,"items":[
			{"title":"Dev","companyName":"Acme","companyAddress":"København","url":"/job/nodetail","publishedDate":"05-07-2026"}
		]}`},
		failDetail: map[string]bool{"nodetail": true},
	}
	jobs, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{Company: "JobiDanmark", Provider: "jobdanmark"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1", len(jobs))
	}
	if jobs[0].Description != "" {
		t.Errorf("Description = %q, want empty on missing detail", jobs[0].Description)
	}
	// Falls back to the list publishedDate (DD-MM-YYYY -> 2026-07-05).
	if jobs[0].PostedAt == nil || jobs[0].PostedAt.Format("2006-01-02") != "2026-07-05" {
		t.Errorf("PostedAt = %v, want 2026-07-05 fallback", jobs[0].PostedAt)
	}
}

// An item with no url to key on is dropped. One that lost its title or employer cannot be stored,
// but the row stored before is still open, so it must not read as unlisted.
func TestJobdanmarkIncompleteItems(t *testing.T) {
	fake := &jobdanmarkHTTP{pages: map[int]string{1: `{"totalPages":1,"totalItems":1,"items":[
		{"title":"","companyName":"Acme","url":"/job/a"},
		{"title":"No company","companyName":"","url":"/job/b"},
		{"title":"No url","companyName":"Acme","url":""},
		{"title":"Good","companyName":"Acme","url":"/job/ok"}
	]}`}}
	jobs, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{Company: "JobiDanmark", Provider: "jobdanmark"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	byID := jobsByID(jobs)
	if len(jobs) != 3 || byID["ok"].Title != "Good" || byID["ok"].Deferred {
		t.Fatalf("got %+v, want the complete item and the two that carry an id", jobs)
	}
	if !byID["a"].Deferred || !byID["b"].Deferred {
		t.Errorf("got %+v, want the items without a title or an employer deferred by their identity", jobs)
	}
	if len(fake.gotDetails) != 1 {
		t.Errorf("read details %v, want only the complete item's", fake.gotDetails)
	}
}

// A trailing slash or tracking query on the item URL must not defeat the id or leak into the
// stored URL: the slug is the last real path segment and the URL is stripped of query/fragment.
func TestJobdanmarkFetchNormalizesURL(t *testing.T) {
	fake := &jobdanmarkHTTP{pages: map[int]string{1: `{"totalPages":1,"totalItems":1,"items":[
		{"title":"A","companyName":"Acme","url":"/job/acme-dev/"},
		{"title":"B","companyName":"Acme","url":"/job/other-role?utm=x#frag"}
	]}`}}
	jobs, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{Company: "JobiDanmark", Provider: "jobdanmark"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	byID := map[string]string{}
	for _, j := range jobs {
		byID[j.ExternalID] = j.URL
	}
	if got := byID["acme-dev"]; got != "https://jobdanmark.dk/job/acme-dev" {
		t.Errorf("trailing-slash URL: id=acme-dev URL=%q", got)
	}
	if got := byID["other-role"]; got != "https://jobdanmark.dk/job/other-role" {
		t.Errorf("query URL: id=other-role URL=%q (query/fragment must be stripped)", got)
	}
}

// jobdanmarkPage is a search page stating pages and total, with the postings numbered from to to.
func jobdanmarkPage(pages, total, from, to int) string {
	var items []string
	for i := from; i < to; i++ {
		items = append(items, fmt.Sprintf(`{"title":"A","companyName":"Acme","url":"/job/%d"}`, i))
	}
	return fmt.Sprintf(`{"totalPages":%d,"totalItems":%d,"items":[%s]}`, pages, total, strings.Join(items, ","))
}

// A posting that moved to the next page is kept once. The walk follows a listing that grows onto
// another page, and an answer stating fewer pages does not cut it short.
func TestJobdanmarkFetchPaginates(t *testing.T) {
	fake := &jobdanmarkHTTP{pages: map[int]string{
		1: jobdanmarkPage(3, 80, 0, 30),
		2: jobdanmarkPage(2, 80, 29, 59),
		3: jobdanmarkPage(4, 92, 59, 89),
		4: jobdanmarkPage(4, 92, 89, 92),
	}}
	jobs, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{Company: "JobiDanmark", Provider: "jobdanmark"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 92 || len(fake.gotPages) != 4 {
		t.Errorf("read %d jobs over pages %v, want 92 over [1 2 3 4]", len(jobs), fake.gotPages)
	}
}

func TestJobdanmarkFetchStopsAtTotalPages(t *testing.T) {
	fake := &jobdanmarkHTTP{pages: map[int]string{
		1: `{"totalPages":1,"totalItems":1,"items":[{"title":"A","companyName":"Acme","url":"/job/a"}]}`,
	}}
	if _, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{Company: "JobiDanmark", Provider: "jobdanmark"}); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(fake.gotPages) != 1 {
		t.Errorf("requested pages = %v, want only [1]", fake.gotPages)
	}
}

// The source is swept by source, so a listing that stops short of the stated total must fail rather
// than read as a smaller catalogue.
func TestJobdanmarkFailsOnAnIncompleteListing(t *testing.T) {
	first, third := jobdanmarkPage(3, 90, 0, 30), jobdanmarkPage(3, 90, 60, 90)
	for name, fake := range map[string]*jobdanmarkHTTP{
		"first page fails":              {failPage: map[int]bool{1: true}},
		"first page empty":              {},
		"later page fails":              {pages: map[int]string{1: first, 3: third}, failPage: map[int]bool{2: true}},
		"a page inside the range empty": {pages: map[int]string{1: first, 3: third}},
		"no total stated":               {pages: map[int]string{1: jobdanmarkPage(1, 0, 0, 30)}},
		"more pages than the limit":     {pages: map[int]string{1: jobdanmarkPage(jobdanmarkMaxPages+1, 30, 0, 30)}},
	} {
		if _, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{}); err == nil {
			t.Errorf("%s: Fetch succeeded, want an error", name)
		}
	}
}

// The newest-first listing shrinks while it is walked, so its last page can be empty by the time
// the walk gets there.
func TestJobdanmarkLastPageMayEmptyDuringTheWalk(t *testing.T) {
	fake := &jobdanmarkHTTP{pages: map[int]string{1: jobdanmarkPage(2, 31, 0, 30)}}
	jobs, err := NewJobdanmark(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil || len(jobs) != 30 {
		t.Fatalf("read %d jobs, err %v; want the 30 postings left and no error", len(jobs), err)
	}
}

var _ jobdanmarkClient = (*jobdanmarkHTTP)(nil)
