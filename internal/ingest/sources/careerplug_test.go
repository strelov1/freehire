package sources

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// careerplugDetailA/B are CareerPlug job pages: server-rendered HTML whose payload is the
// schema.org JobPosting ld+json. jobLocation is a single Place; hiringOrganization names the
// (per-posting, franchise-level) employer.
const careerplugDetailA = `<html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"JobPosting",
"title":"Restaurant Team Member","description":"<div>Serve guests.</div><script>x()<\/script>",
"datePosted":"2026-06-20T12:00:00+00:00","employmentType":"FULL_TIME",
"hiringOrganization":{"@type":"Organization","name":"Golden Corral - Concord"},
"jobLocation":{"@type":"Place","address":{"@type":"PostalAddress","addressLocality":"Concord","addressRegion":"CA","addressCountry":"US"}}}</script>
</head><body>Apply</body></html>`

const careerplugDetailB = `<html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"JobPosting",
"title":"Shift Lead","description":"<p>Lead a shift.</p>","datePosted":"2026-06-19T09:00:00+00:00",
"hiringOrganization":{"@type":"Organization","name":"Golden Corral - Reno"},
"jobLocation":{"@type":"Place","address":{"@type":"PostalAddress","addressLocality":"Reno","addressRegion":"NV","addressCountry":"US"}}}</script>
</head><body>Apply</body></html>`

// careerplugList1/2 are the paginated /jobs listing pages: each links its postings as
// /jobs/<id>, and a job is linked twice (title + row) so the adapter must de-dup.
const careerplugList1 = `<html><body><div id="job_table">
<a href="/jobs/100"><span class="name">Restaurant Team Member</span></a>
<a href="/jobs/100">Apply</a>
<a href="/about">About</a>
<a href="/jobs?page=2">Next</a>
</div></body></html>`

const careerplugList2 = `<html><body><div id="job_table">
<a href="/jobs/200"><span class="name">Shift Lead</span></a>
</div></body></html>`

// A listing still yielding new links past the page cap is a truncated walk, not a genuinely
// exhausted one, and must fail the whole Fetch rather than silently return the links gathered
// so far — that partial-success shape is exactly what forced freehire#2337's revert (see the
// fullBoardListing marker's bar, internal/ingest/sources/markers.go, and
// TestCrawlAllPagedLinksErrorsWhenCapTruncatesWalk for the same contract on the shared helper).
// pagedFake (html_test.go) serves the endless listing; careerplug's own link shape is
// "/jobs/<numeric-id>", which its numeric-page hrefs coincidentally satisfy.
func TestCareerPlugFetchFailsWhenListingExceedsThePageCap(t *testing.T) {
	_, err := NewCareerPlug(pagedFake{HrefPrefix: "/jobs/"}).Fetch(context.Background(), CompanyEntry{
		Company: "Acme", Provider: "careerplug", Board: "acme",
	})
	if err == nil {
		t.Fatal("Fetch succeeded despite the listing still yielding new links past the page cap — a truncated walk must not be returned as a partial success")
	}
}

func TestCareerPlugProvider(t *testing.T) {
	if got := NewCareerPlug(nil).Provider(); got != "careerplug" {
		t.Errorf("Provider() = %q, want %q", got, "careerplug")
	}
}

func TestCareerPlugMarkers(t *testing.T) {
	s := NewCareerPlug(nil)
	if _, ok := s.(fullBoardListing); !ok {
		t.Error("careerplug should implement the fullBoardListing marker")
	}
}

func TestCareerPlugRegisteredAsFullBoardListing(t *testing.T) {
	if !FullBoardListingProviders(All(nil))["careerplug"] {
		t.Error("FullBoardListingProviders(All(nil)) should include careerplug")
	}
}

func TestCareerPlugJobID(t *testing.T) {
	cases := map[string]string{
		"https://acme.careerplug.com/jobs/932346": "932346",
		"/jobs/100":    "100",
		"/jobs?page=2": "",
		"/jobs":        "",
		"/about":       "",
	}
	for u, want := range cases {
		if got := careerplugJobID(u); got != want {
			t.Errorf("careerplugJobID(%q) = %q, want %q", u, got, want)
		}
	}
}

func TestCareerPlugFetchPaginatesThenMaps(t *testing.T) {
	// Contains-matching, so the most specific routes (the detail ids, then page=2) come
	// before the bare /jobs page-1 listing.
	fake := (&routedHTTP{}).
		route("/jobs/100", careerplugDetailA).
		route("/jobs/200", careerplugDetailB).
		route("/jobs?page=2", careerplugList2).
		route("/jobs", careerplugList1)

	jobs, err := NewCareerPlug(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Golden Corral", Provider: "careerplug", Board: "golden-corral-careers",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (paginated across two listing pages, links de-duped)", len(jobs))
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	a, ok := byID["100"]
	if !ok {
		t.Fatalf("missing job 100; got %v", byID)
	}
	if a.Title != "Restaurant Team Member" || a.Company != "Golden Corral - Concord" {
		t.Errorf("job 100: got title=%q company=%q", a.Title, a.Company)
	}
	if a.Location != "Concord, CA, US" {
		t.Errorf("job 100 location = %q, want %q", a.Location, "Concord, CA, US")
	}
	if a.URL != "https://golden-corral-careers.careerplug.com/jobs/100" {
		t.Errorf("job 100 URL = %q (relative href must resolve against the board host)", a.URL)
	}
	if strings.Contains(a.Description, "<script>") {
		t.Errorf("job 100 description not sanitized: %q", a.Description)
	}
	if a.PostedAt == nil || !a.PostedAt.Equal(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("job 100 PostedAt = %v", a.PostedAt)
	}
	if _, ok := byID["200"]; !ok {
		t.Errorf("missing job 200 (second listing page not followed)")
	}
}

func TestCareerPlugFetchNewRefreshesKnownJobsAndHydratesNewJobs(t *testing.T) {
	fake := (&routedHTTP{}).
		route("/jobs/200", careerplugDetailB).
		route("/jobs?page=2", careerplugList2).
		route("/jobs", careerplugList1)
	src, ok := NewCareerPlug(fake).(HydratingSource)
	if !ok {
		t.Fatal("CareerPlug should implement HydratingSource")
	}
	jobs, err := src.FetchNew(context.Background(), CompanyEntry{Board: "acme", Company: "Golden Corral"},
		func(id string) bool { return id == "100" })
	if err != nil || len(jobs) != 2 {
		t.Fatalf("FetchNew = %+v, %v, want two jobs", jobs, err)
	}
	if known := jobs[0]; !known.SeenRefresh || known.ExternalID != "100" || known.URL != "https://acme.careerplug.com/jobs/100" {
		t.Errorf("known posting = %+v, want a refresh by listing identity", known)
	}
	if newJob := jobs[1]; newJob.SeenRefresh || newJob.ExternalID != "200" || newJob.Company != "Golden Corral - Reno" || !strings.Contains(newJob.Description, "Lead a shift.") {
		t.Errorf("new posting = %+v, want hydrated franchise posting", newJob)
	}
	if fake.calls != 4 {
		t.Errorf("requests = %d, want three listing pages and one detail", fake.calls)
	}
}

// CareerPlug's detail page is its only source for a new posting's content, so
// dropping a failed detail leaves a live vacancy missing from a crawl that reported no failure — which the
// stale sweep reads as a removal. Both ways of failing to READ the page must therefore yield a
// marker: the request failing, and the page arriving without the ld+json the mapping needs. The
// second is not hypothetical — an interstitial, a consent wall or a markup change all serve 200
// with no JobPosting on it.
func TestCareerPlugUnreadableDetailIsMarkedNotDropped(t *testing.T) {
	for name, fake := range map[string]*routedHTTP{
		"transport failure": (&routedHTTP{}).
			routeErr("/jobs/200", errors.New("connection reset by peer")).
			route("/jobs/100", careerplugDetailA).
			route("/jobs?page=2", careerplugList2).
			route("/jobs", careerplugList1),
		"page carries no JobPosting": (&routedHTTP{}).
			route("/jobs/200", `<html><body>Checking your browser…</body></html>`).
			route("/jobs/100", careerplugDetailA).
			route("/jobs?page=2", careerplugList2).
			route("/jobs", careerplugList1),
	} {
		t.Run(name, func(t *testing.T) {
			jobs, err := NewCareerPlug(fake).Fetch(context.Background(), CompanyEntry{
				Company: "Golden Corral", Provider: "careerplug", Board: "acme",
			})
			if err != nil {
				t.Fatalf("Fetch should not abort the board on one unreadable detail: %v", err)
			}
			read := readPostings(jobs)
			if len(read) != 1 || read[0].ExternalID != "100" {
				t.Fatalf("read = %v, want only the posting whose detail answered", read)
			}
			markers := unreadableMarkers(jobs)
			if len(markers) != 1 || markers[0].ExternalID != "200" {
				t.Fatalf("unreadable markers = %v, want one for the posting whose detail did not", markers)
			}
			if markers[0].Company != "Golden Corral" {
				t.Errorf("marker Company = %q, want the ENTRY's employer — the page that would have named "+
					"the franchise is the page we could not read, and the marker names the close scope "+
					"the run withholds", markers[0].Company)
			}
		})
	}
}

// An account with one posting answers GET /jobs with a redirect into that posting's application
// form, whose anchors are the form's Spanish variant and the app.careerplug.com twin. Both name the
// posting, so the listing must yield its canonical page once: the form in another language carries
// a translated title.
func TestCareerPlugApplyFormListingReadsThePostingPage(t *testing.T) {
	form, err := os.ReadFile("testdata/careerplug/apply_form.html")
	if err != nil {
		t.Fatal(err)
	}
	fake := (&routedHTTP{}).
		route("?loc=es", strings.Replace(string(form), "Certified Personal Trainer", "Entrenador personal certificado", 2)).
		route("/jobs/3697864", string(form)).
		route("/jobs", string(form))

	jobs, err := NewCareerPlug(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Acme Fitness", Provider: "careerplug", Board: "acme-fitness",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want the one posting: %+v", len(jobs), jobs)
	}
	j := jobs[0]
	if j.ExternalID != "3697864" || j.URL != "https://acme-fitness.careerplug.com/jobs/3697864" {
		t.Errorf("identity = %q %q, want the posting id and its canonical page", j.ExternalID, j.URL)
	}
	if j.Title != "Certified Personal Trainer" {
		t.Errorf("Title = %q, want the posting page's own", j.Title)
	}
}

// The other half of the distinction: 404 is the platform's own answer that the posting is gone.
// That is evidence, so the crawl drops it and the board's coverage stays complete — otherwise a
// board whose listing has gone stale could never retire anything.
func TestCareerPlugGoneDetailDropsThePosting(t *testing.T) {
	fake := (&routedHTTP{}).
		routeErr("/jobs/200", &StatusError{Method: "GET", Code: 404, URL: "https://acme.careerplug.com/jobs/200"}).
		route("/jobs/100", careerplugDetailA).
		route("/jobs?page=2", careerplugList2).
		route("/jobs", careerplugList1)

	jobs, err := NewCareerPlug(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Golden Corral", Provider: "careerplug", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "100" {
		t.Fatalf("got %v, want only the kept posting — a 404 is evidence, not a hole", jobs)
	}
}
