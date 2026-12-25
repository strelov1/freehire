package sources

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// startupjobsCatalogue is a small but complete site: postings in the sitemap (old) and in the
// window (new), some stored already, some not technical, one from a covered employer.
func startupjobsCatalogue(t *testing.T) (startupjobsFakeFeed, *startupjobsFakeIndex) {
	t.Helper()
	old := startupjobsSince - 7*86400
	recent := startupjobsSince + 3600
	records := []map[string]any{
		startupjobsRecord(t, 100, old, "Backend Engineer", "Acme"),     // stored
		startupjobsRecord(t, 101, old, "Data Engineer", "Acme"),        // backlog, technical
		startupjobsRecord(t, 102, old, "Registered Nurse", "Acme"),     // backlog
		startupjobsRecord(t, 200, recent, "Platform Engineer", "Acme"), // window, stored
		startupjobsRecord(t, 201, recent, "Frontend Engineer", "Acme"), // window, new
		startupjobsRecord(t, 202, recent, "SRE", "Covered Co"),         // window, covered employer
	}
	feed := startupjobsFakeFeed{posts: []string{
		"https://startup.jobs/posting-100", "https://startup.jobs/posting-101",
		"https://startup.jobs/posting-102",
		"https://startup.jobs/posting-99", // removed since the sitemap: the index no longer knows it
	}}
	return feed, &startupjobsFakeIndex{records: records}
}

// The whole run: the sitemap refreshes what is stored, the window and the backlog bring the
// rest with their metadata, and a body is bought only for a posting the pipeline will keep. A
// covered or rejected posting is yielded body-less so the pipeline still decides and counts it.
func TestStartupJobsFetchNewGatedBuysOnlyBodiesThePipelineKeeps(t *testing.T) {
	feed, idx := startupjobsCatalogue(t)
	site := newStartupjobsFakeSite(t)
	s := newStartupjobsTest(site, feed, idx, 0)

	var askedAbout []string
	gate := DetailGate{
		Covered: func(names []string) map[string]bool {
			askedAbout = names
			return map[string]bool{"Covered Co": true}
		},
	}
	seen := func(id string) bool { return id == "100" || id == "200" }
	jobs, err := s.FetchNewGated(context.Background(), CompanyEntry{Provider: "startupjobs"}, seen, gate)
	if err != nil {
		t.Fatalf("FetchNewGated: %v", err)
	}
	if len(askedAbout) != 4 {
		t.Errorf("coverage asked about %v, want the four candidates' employers", askedAbout)
	}
	want := []string{"https://startup.jobs/posting-101", "https://startup.jobs/posting-102", "https://startup.jobs/posting-201"}
	if got := site.postingsAsked(); !slices.Equal(got, want) {
		t.Errorf("posting pages fetched = %v, want only %v", got, want)
	}

	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	if len(jobs) != 6 {
		t.Fatalf("got %d jobs (%v), want 6", len(jobs), byID)
	}
	if j := byID["100"]; !j.SeenRefresh || j.URL != "https://startup.jobs/posting-100" {
		t.Errorf("stored sitemap posting = %+v, want a refresh by identity", j)
	}
	if j := byID["200"]; !j.SeenRefresh || j.Title != "Platform Engineer" {
		t.Errorf("stored window posting = %+v, want a refresh carrying its title", j)
	}
	for _, id := range []string{"101", "102", "201"} {
		if j := byID[id]; !strings.Contains(j.Description, "Fonzi Match Day") {
			t.Errorf("new posting %s description = %q, want the posting page's JobPosting body", id, j.Description)
		}
	}
	for _, id := range []string{"202"} {
		if j := byID[id]; j.Description != "" || j.SeenRefresh {
			t.Errorf("posting %s: description %q seenRefresh %v, want body-less and new", id, j.Description, j.SeenRefresh)
		}
	}
	if _, ok := byID["99"]; ok {
		t.Error("a posting the index no longer knows must not be yielded")
	}
	if idx.gotHeaders["X-Algolia-Application-Id"] != "4CQMTMMK73" || idx.gotHeaders["X-Algolia-API-Key"] != "test-secured-search-key" {
		t.Errorf("credentials sent = %v, want the homepage's", idx.gotHeaders)
	}
	if idx.gotURL != "https://4cqmtmmk73-dsn.algolia.net/1/indexes/Post_production/query" {
		t.Errorf("algolia url = %q", idx.gotURL)
	}
}

// fullCatalog lets the sweep close by source whatever a run did not list, so every way the
// listing can come back incomplete must fail the run instead.
func TestStartupJobsRefusesAnIncompleteListing(t *testing.T) {
	never := func(string) bool { return false }

	feed, idx := startupjobsCatalogue(t)
	idx.failOnQuery = 2
	if jobs, err := newStartupjobsTest(newStartupjobsFakeSite(t), feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, never); err == nil || jobs != nil {
		t.Errorf("a failed Algolia query: jobs=%d err=%v, want no jobs and an error", len(jobs), err)
	}

	feed, idx = startupjobsCatalogue(t)
	for i := range 40 { // the index holds far more pre-window postings than the sitemap lists
		idx.records = append(idx.records, startupjobsRecord(t, 300+i, startupjobsSince-86400, "Backend Engineer", "Acme"))
	}
	_, err := newStartupjobsTest(newStartupjobsFakeSite(t), feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, never)
	if err == nil || !strings.Contains(err.Error(), "sitemap lists") {
		t.Errorf("a short sitemap: err = %v, want the refusal", err)
	}

	feed, idx = startupjobsCatalogue(t)
	feed.lastMod = "2026-10-12T03:00"
	_, err = newStartupjobsTest(newStartupjobsFakeSite(t), feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, never)
	if err == nil || !strings.Contains(err.Error(), "sitemap generated") {
		t.Errorf("a stale sitemap: err = %v, want the refusal", err)
	}
}

// The budget bounds one run's posting-page requests; what it leaves out is not yielded, so it
// stays new and is offered again by a later run.
func TestStartupJobsHydrationBudgetDefersTheRest(t *testing.T) {
	feed, idx := startupjobsCatalogue(t)
	site := newStartupjobsFakeSite(t)
	jobs, err := newStartupjobsTest(site, feed, idx, 1).FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(site.postingsAsked()) != 1 || len(jobs) != 1 {
		t.Errorf("fetched %d pages and yielded %d jobs, want 1 and 1", len(site.postingsAsked()), len(jobs))
	}
}

// A 404 is the platform saying the posting is gone: dropped, and not a reason to fail the run.
// A refusal is about the IP: the rest of the run's hydration stops, and a run that read nothing
// it needed fails, because "listed postings, read none" is how the Cloudflare wall looks.
func TestStartupJobsPostingPageFailures(t *testing.T) {
	never := func(string) bool { return false }

	feed, idx := startupjobsCatalogue(t)
	site := newStartupjobsFakeSite(t)
	site.status["https://startup.jobs/posting-101"] = http.StatusNotFound
	jobs, err := newStartupjobsTest(site, feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, never)
	if err != nil {
		t.Fatalf("a gone posting failed the run: %v", err)
	}
	if len(jobs) != 5 {
		t.Errorf("got %d jobs, want the 5 readable ones", len(jobs))
	}

	// Every page gone is an answer about every posting, not the wall.
	feed, idx = startupjobsCatalogue(t)
	gone := newStartupjobsFakeSite(t)
	for _, id := range []int{100, 101, 102, 200, 201, 202} {
		gone.status[fmt.Sprintf("https://startup.jobs/posting-%d", id)] = http.StatusGone
	}
	if _, err := newStartupjobsTest(gone, feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, never); err != nil {
		t.Errorf("every posting gone failed the run: %v", err)
	}

	feed, idx = startupjobsCatalogue(t)
	refused := newStartupjobsFakeSite(t)
	for _, id := range []int{100, 101, 102, 200, 201, 202} {
		refused.status[fmt.Sprintf("https://startup.jobs/posting-%d", id)] = http.StatusForbidden
	}
	_, err = newStartupjobsTest(refused, feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, never)
	if err == nil || !strings.Contains(err.Error(), "read none") {
		t.Errorf("err = %v, want the read-none failure", err)
	}
	if n := len(refused.postingsAsked()); n > startupjobsDetailWorkers {
		t.Errorf("asked for %d posting pages after the edge refused; want at most the %d already in flight", n, startupjobsDetailWorkers)
	}
}

// Hydration stops inside a margin the run's fetch window leaves for the pipeline's writes, as
// the count budget stops it: the rest is deferred, so the board returns inside the window
// instead of being interrupted at the deadline. A truncated run drops the source sweep, which
// is the only sweep a fullCatalog provider has (#5228).
func TestStartupJobsHydrationStopsBeforeTheDeadline(t *testing.T) {
	seen := func(id string) bool { return id == "100" || id == "200" }
	feed, idx := startupjobsCatalogue(t)
	for i := range 10 {
		idx.records = append(idx.records, startupjobsRecord(t, 300+i, startupjobsSince-86400, "Backend Engineer", fmt.Sprintf("Co %d", i)))
		feed.posts = append(feed.posts, fmt.Sprintf("https://startup.jobs/posting-%d", 300+i))
	}
	site := newStartupjobsFakeSite(t)
	site.hangFor = time.Second // every posting page takes a second
	s := newStartupjobsTest(site, feed, idx, 0)
	s.deadlineMargin = 1500 * time.Millisecond
	// Two workers read two pages a second: the pairs starting at 0s and 1s answer; at 2s the
	// window has a second left, inside the margin, so the last ten are deferred.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	jobs, err := s.FetchNew(ctx, CompanyEntry{}, seen)
	if err != nil {
		t.Fatalf("a run that ran out of time for its pages failed: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatalf("the fetch window closed under the crawl: %v", ctx.Err())
	}
	if hydrated := len(jobs) - 2; hydrated != 4 || len(site.postingsAsked()) != 4 {
		t.Errorf("hydrated %d after asking for %d pages, want 4 and 4: the rest must be deferred at the margin", hydrated, len(site.postingsAsked()))
	}
}

// The edge now fails most pages without a 403/429, and reading them all costs the whole fetch
// window. A run of unreadable pages in a row ends the hydration as a refusal does; a readable
// page in between resets it, and the run still fails when nothing it needed answered.
func TestStartupJobsHydrationStopsAfterConsecutiveUnreadablePages(t *testing.T) {
	// 100 and 200 are stored; the new ones are 101, 102, 201, 202 and 300..309.
	seen := func(id string) bool { return id == "100" || id == "200" }
	hydrated := func(site *startupjobsFakeSite) ([]Job, error) {
		feed, idx := startupjobsCatalogue(t)
		for i := range 10 {
			idx.records = append(idx.records, startupjobsRecord(t, 300+i, startupjobsSince-86400, "Backend Engineer", fmt.Sprintf("Co %d", i)))
			feed.posts = append(feed.posts, fmt.Sprintf("https://startup.jobs/posting-%d", 300+i))
		}
		return newStartupjobsTest(site, feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, seen)
	}
	withBody := func(jobs []Job) int {
		n := 0
		for _, j := range jobs {
			if j.Description != "" {
				n++
			}
		}
		return n
	}
	unreadable := func(site *startupjobsFakeSite, extra ...int) {
		for i := range 10 {
			site.status[fmt.Sprintf("https://startup.jobs/posting-%d", 300+i)] = http.StatusBadGateway
		}
		for _, id := range extra {
			site.status[fmt.Sprintf("https://startup.jobs/posting-%d", id)] = http.StatusBadGateway
		}
	}

	// 201, 202, 101 and 102 are readable and come first, then 300 upwards, all unreadable. The
	// stop lands five unreadable results in, give or take a page a worker had queued, and the
	// rest are never asked for: not the whole budget of fourteen.
	site := newStartupjobsFakeSite(t)
	unreadable(site)
	jobs, err := hydrated(site)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if n := withBody(jobs); n < 3 || n > 4 {
		t.Errorf("hydrated %d of the 4 readable postings; asked %v", n, site.postingsAsked())
	}
	if asked := site.postingsAsked(); len(asked) == 14 {
		t.Errorf("asked for every page despite five unreadable in a row; want the run to stop and defer the rest")
	}

	// A readable page between the unreadable ones keeps the run going: with a readable one every
	// two, no five results in a row are unreadable however the two workers interleave.
	site = newStartupjobsFakeSite(t)
	unreadable(site)
	for _, id := range []int{302, 304, 306, 308} {
		site.status[fmt.Sprintf("https://startup.jobs/posting-%d", id)] = 0
	}
	jobs, err = hydrated(site)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if n := withBody(jobs); n != 8 || len(site.postingsAsked()) != 14 {
		t.Errorf("hydrated %d of %d pages asked, want 8 of 14: a readable page must reset the run", n, len(site.postingsAsked()))
	}

	// The wall is still a failure, not a quiet source: every page unreadable fails the run.
	site = newStartupjobsFakeSite(t)
	unreadable(site, 101, 102, 201, 202)
	if _, err := hydrated(site); err == nil || !strings.Contains(err.Error(), "read none") {
		t.Errorf("err = %v, want the read-none failure", err)
	}
}

// A gone page is an answer: when the consecutive-unreadable stop defers the readable pages that
// would have followed it, the run must not fail as if the site had answered nothing.
func TestStartupJobsGoneAnswerKeepsARunTheStopCutShort(t *testing.T) {
	seen := func(id string) bool { return id == "100" || id == "200" }
	feed, idx := startupjobsCatalogue(t)
	for i := range 10 {
		idx.records = append(idx.records, startupjobsRecord(t, 300+i, startupjobsSince-86400, "Backend Engineer", fmt.Sprintf("Co %d", i)))
		feed.posts = append(feed.posts, fmt.Sprintf("https://startup.jobs/posting-%d", 300+i))
	}
	site := newStartupjobsFakeSite(t)
	for _, id := range []int{201, 202, 101, 102} {
		site.status[fmt.Sprintf("https://startup.jobs/posting-%d", id)] = http.StatusGone
	}
	for i := range 9 {
		site.status[fmt.Sprintf("https://startup.jobs/posting-%d", 300+i)] = http.StatusBadGateway
	}
	// 309 stays readable but sits behind nine unreadable pages, so the stop defers it.
	if _, err := newStartupjobsTest(site, feed, idx, 0).FetchNew(context.Background(), CompanyEntry{}, seen); err != nil {
		t.Fatalf("a run the site answered with gone pages failed: %v", err)
	}
}
