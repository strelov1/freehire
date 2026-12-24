package sources

import (
	"bytes"
	"compress/gzip"
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func sitemapLDJSONURLSet(locs ...string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, loc := range locs {
		b.WriteString("<url><loc>" + loc + "</loc></url>")
	}
	b.WriteString("</urlset>")
	return b.String()
}

func sitemapLDJSONIndex(locs ...string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, loc := range locs {
		b.WriteString("<sitemap><loc>" + loc + "</loc></sitemap>")
	}
	b.WriteString("</sitemapindex>")
	return b.String()
}

func sitemapLDJSONPage(title, company, description, employment string) string {
	return `<!doctype html><html><head>` +
		`<script type="application/ld+json">{"@context":"https://schema.org","@type":"JobPosting",` +
		`"title":"` + title + `","description":"` + description + `",` +
		`"datePosted":"2026-10-01","employmentType":` + employment + `,` +
		`"jobLocationType":"TELECOMMUTE",` +
		`"hiringOrganization":{"@type":"Organization","name":"` + company + `"},` +
		`"jobLocation":{"@type":"Place","address":{"addressLocality":"Austin","addressRegion":"TX","addressCountry":"US"}}` +
		`}</script></head><body></body></html>`
}

func gzipString(t *testing.T, raw string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestSitemapLDJSONHydratesMatchingJobPages(t *testing.T) {
	jobURL := "https://jobs.example.com/jobs/engineer"
	productURL := "https://jobs.example.com/products/widget"
	emptyURL := "https://jobs.example.com/jobs/about"
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONURLSet(jobURL, productURL, emptyURL)).
		route(jobURL, sitemapLDJSONPage("Engineer", "Example Agency", "&lt;p&gt;Build it.&lt;/p&gt;", `"FULL_TIME"`)).
		route(emptyURL, "<html><body>about</body></html>").
		route(productURL, sitemapLDJSONPage("Widget", "Shop", "A product", `"FULL_TIME"`))

	jobs, err := (sitemapldjson{http: fake, maxNew: 20}).FetchNew(
		context.Background(),
		CompanyEntry{
			Company:  "Gov Portal",
			Provider: "sitemapldjson",
			Board:    "https://jobs.example.com/sitemap.xml",
			Region:   "/jobs/",
		},
		func(string) bool { return false },
	)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1 (product filtered, about page skipped)", len(jobs))
	}
	j := jobs[0]
	if j.Title != "Engineer" || j.Company != "Example Agency" {
		t.Errorf("title/company = %q/%q", j.Title, j.Company)
	}
	if j.ExternalID != jobURL || j.URL != jobURL {
		t.Errorf("id/url = %q/%q", j.ExternalID, j.URL)
	}
	if !strings.Contains(j.Description, "Build it.") {
		t.Errorf("description = %q", j.Description)
	}
	if j.WorkMode != "remote" || !j.Remote {
		t.Errorf("work mode = %q remote=%v", j.WorkMode, j.Remote)
	}
	if j.EmploymentType != "full_time" {
		t.Errorf("employment = %q", j.EmploymentType)
	}
	if j.PostedAt == nil || j.PostedAt.Year() != 2026 {
		t.Errorf("posted = %v", j.PostedAt)
	}
	if !strings.Contains(j.Location, "Austin") {
		t.Errorf("location = %q", j.Location)
	}
	if len(j.Countries) != 1 || j.Countries[0] != "us" {
		t.Errorf("countries = %v", j.Countries)
	}
	if fake.calls != 3 {
		t.Errorf("calls = %d, want 3 (sitemap + job + about; product not fetched)", fake.calls)
	}
}

func TestSitemapLDJSONApplicationDeadline(t *testing.T) {
	const jobURL = "https://jobs.example.com/jobs/1"
	for _, tc := range []struct {
		name, field, want string
	}{
		{"past date", `,"validThrough":"2020-10-31"`, "2020-10-31"},
		{"board calendar day", `,"validThrough":"2026-10-31T23:59:00-05:00"`, "2026-10-31"},
		{"future date", `,"validThrough":"2099-01-01"`, "2099-01-01"},
		{"missing", "", ""},
		{"invalid date", `,"validThrough":"2026-02-30"`, ""},
		{"unexpected type", `,"validThrough":{}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := `<script type="application/ld+json">{"@type":"JobPosting","title":"Engineer"` + tc.field + `}</script>`
			fake := (&routedHTTP{}).
				route("sitemap.xml", sitemapLDJSONURLSet(jobURL)).
				route(jobURL, page)
			jobs, err := NewSitemapLDJSON(fake).Fetch(t.Context(), CompanyEntry{
				Company: "Example", Board: "https://jobs.example.com/sitemap.xml",
			})
			if err != nil || len(jobs) != 1 {
				t.Fatalf("Fetch returned %d jobs, err = %v, want one job", len(jobs), err)
			}
			var got string
			if deadline := jobs[0].ApplicationDeadline; deadline != nil {
				got = deadline.UTC().Format(time.DateOnly)
			}
			if got != tc.want {
				t.Errorf("application deadline = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSitemapLDJSONCountriesStayWithJobLocation(t *testing.T) {
	jobURL := "https://jobs.example.com/jobs/1"
	page := strings.ReplaceAll(
		sitemapLDJSONPage("Engineer", "Example", "desc", `"FULL_TIME"`),
		`"jobLocation":{"@type":"Place","address":{"addressLocality":"Austin","addressRegion":"TX","addressCountry":"US"}}`,
		`"jobLocation":{"@type":"Place","address":{"addressLocality":"Austin","addressRegion":"TX","addressCountry":"US"}},`+
			`"applicantLocationRequirements":{"@type":"Country","name":"Canada"}`,
	)
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONURLSet(jobURL)).
		route(jobURL, page)
	jobs, err := (sitemapldjson{http: fake, maxNew: 5}).Fetch(
		context.Background(),
		CompanyEntry{Company: "Example", Board: "https://jobs.example.com/sitemap.xml"},
	)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	if len(jobs[0].Countries) != 1 || jobs[0].Countries[0] != "us" {
		t.Errorf("countries = %v, want [us]", jobs[0].Countries)
	}
}

func TestSitemapLDJSONCompanyFallsBackToBoard(t *testing.T) {
	jobURL := "https://jobs.example.com/jobs/1"
	page := strings.ReplaceAll(
		sitemapLDJSONPage("Role", "SHOULD NOT APPEAR", "desc", `"FULL_TIME"`),
		`"hiringOrganization":{"@type":"Organization","name":"SHOULD NOT APPEAR"}`,
		`"hiringOrganization":{"@type":"Organization","name":""}`,
	)
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONURLSet(jobURL)).
		route(jobURL, page)

	jobs, err := (sitemapldjson{http: fake, maxNew: 5}).Fetch(
		context.Background(),
		CompanyEntry{Company: "Gov Portal", Board: "https://jobs.example.com/sitemap.xml"},
	)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Company != "Gov Portal" {
		t.Fatalf("jobs = %+v, want board company", jobs)
	}
}

func TestSitemapLDJSONSeenSkipsDetail(t *testing.T) {
	jobURL := "https://jobs.example.com/jobs/engineer"
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONURLSet(jobURL)).
		routeErr(jobURL, errSentinel("detail must not be fetched"))

	jobs, err := (sitemapldjson{http: fake, maxNew: 5}).FetchNew(
		context.Background(),
		CompanyEntry{Company: "Example", Board: "https://jobs.example.com/sitemap.xml"},
		func(id string) bool { return id == jobURL },
	)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 1 || !jobs[0].SeenRefresh || jobs[0].ExternalID != jobURL {
		t.Fatalf("jobs = %+v, want one SeenRefresh", jobs)
	}
}

func TestSitemapLDJSONBoundsNewDetails(t *testing.T) {
	locs := make([]string, 5)
	for i := range locs {
		locs[i] = "https://jobs.example.com/jobs/" + string(rune('a'+i))
	}
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONURLSet(locs...)).
		route("/jobs/", sitemapLDJSONPage("Role", "Co", "desc", `"FULL_TIME"`))

	jobs, err := (sitemapldjson{http: fake, maxNew: 2}).FetchNew(
		context.Background(),
		CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
		func(string) bool { return false },
	)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if read, left := readPostings(jobs), unreadableMarkers(jobs); len(read) != 2 || len(left) != 3 {
		t.Fatalf("read %d and left %d, want 2 and 3", len(read), len(left))
	}
	if fake.calls != 3 {
		t.Errorf("calls = %d, want 3 (sitemap + 2 details)", fake.calls)
	}
	// Every listed page is accounted for by the identity a read would store, and one left for a
	// later run is deferred: a plain unreadable marker would withhold the board's close.
	for _, j := range jobs {
		if !slices.Contains(locs, j.ExternalID) || j.URL != j.ExternalID || j.Unreadable != j.Deferred {
			t.Errorf("job = %+v, want a listed page, deferred when unread", j)
		}
	}
}

// A page that gave no answer keeps its listing identity, so a stored posting due for a re-read
// is refreshed rather than closed. A page that answered it is gone, or answered with no posting,
// names nothing to keep.
func TestSitemapLDJSONDefersAPageThatGaveNoAnswer(t *testing.T) {
	const base = "https://jobs.example.com/jobs/"
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONURLSet(base+"read", base+"refused", base+"gone", base+"about")).
		route(base+"read", sitemapLDJSONPage("Role", "Co", "desc", `"FULL_TIME"`)).
		routeErr(base+"refused", &StatusError{Method: "GET", Code: 403, URL: base + "refused"}).
		routeErr(base+"gone", &StatusError{Method: "GET", Code: 404, URL: base + "gone"}).
		route(base+"about", "<html><body>about</body></html>")

	jobs, err := (sitemapldjson{http: fake, maxNew: 10}).FetchNew(
		context.Background(),
		CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
		func(string) bool { return false },
	)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if read := readPostings(jobs); len(read) != 1 || read[0].ExternalID != base+"read" {
		t.Errorf("read = %+v, want the one posting that answered", read)
	}
	if left := unreadableMarkers(jobs); len(left) != 1 || left[0].ExternalID != base+"refused" || !left[0].Deferred {
		t.Errorf("left = %+v, want the one page that gave no answer, deferred", left)
	}
}

func TestSitemapLDJSONReadsGzipAndIndex(t *testing.T) {
	jobURL := "https://jobs.example.com/jobs/engineer"
	child := "https://jobs.example.com/jobs.xml.gz"
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONIndex(child)).
		route("jobs.xml.gz", gzipString(t, sitemapLDJSONURLSet(jobURL))).
		route(jobURL, sitemapLDJSONPage("Engineer", "Co", "desc", `["FULL_TIME","OTHER"]`))

	jobs, err := (sitemapldjson{http: fake, maxNew: 5}).Fetch(
		context.Background(),
		CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
	)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Title != "Engineer" || jobs[0].EmploymentType != "full_time" {
		t.Fatalf("jobs = %+v", jobs)
	}
}

func TestSitemapLDJSONChildSitemapFailureFailsTheBoard(t *testing.T) {
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONIndex("https://jobs.example.com/jobs.xml")).
		routeErr("jobs.xml", errSentinel("origin down"))

	_, err := (sitemapldjson{http: fake, maxNew: 5}).Fetch(
		context.Background(),
		CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
	)
	if err == nil {
		t.Fatal("Fetch error = nil, want child sitemap failure")
	}
}

// An index entry that names no readable document hides part of the listing, and a board read
// that way must not look complete.
func TestSitemapLDJSONUnresolvableChildFailsTheBoard(t *testing.T) {
	jobURL := "https://jobs.example.com/jobs/engineer"
	for _, child := range []string{"", "ftp://jobs.example.com/more.xml", "https://jobs.example.com/%zz.xml"} {
		fake := (&routedHTTP{}).
			route("sitemap.xml", sitemapLDJSONIndex("https://jobs.example.com/jobs.xml", child)).
			route("jobs.xml", sitemapLDJSONURLSet(jobURL)).
			route(jobURL, sitemapLDJSONPage("Engineer", "Co", "desc", `"FULL_TIME"`))
		_, err := (sitemapldjson{http: fake, maxNew: 5}).Fetch(
			context.Background(),
			CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
		)
		if err == nil {
			t.Errorf("child %q: Fetch error = nil, want the board to fail", child)
		}
	}
}

func TestSitemapLDJSONRejectsANonSitemapAndANonURL(t *testing.T) {
	fake := (&routedHTTP{}).route("sitemap.xml", "<html><body>nope</body></html>")
	_, err := (sitemapldjson{http: fake, maxNew: 5}).Fetch(
		context.Background(),
		CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
	)
	if err == nil {
		t.Fatal("Fetch error = nil, want non-sitemap body")
	}
	_, err = (sitemapldjson{http: fake, maxNew: 5}).Fetch(
		context.Background(),
		CompanyEntry{Company: "Co", Board: "not-a-url"},
	)
	if err == nil {
		t.Fatal("Fetch error = nil, want rejected board")
	}
}

func TestSitemapLDJSONResolvesRelativeLocs(t *testing.T) {
	jobURL := "https://jobs.example.com/jobs/engineer"
	fake := (&routedHTTP{}).
		route("sitemap.xml", sitemapLDJSONURLSet("/jobs/engineer?utm=1")).
		route(jobURL, sitemapLDJSONPage("Engineer", "Co", "desc", `"FULL_TIME"`))

	jobs, err := (sitemapldjson{http: fake, maxNew: 5}).Fetch(
		context.Background(),
		CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
	)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	if jobs[0].ExternalID != jobURL {
		t.Errorf("id = %q, want query stripped", jobs[0].ExternalID)
	}
	if jobs[0].URL != "https://jobs.example.com/jobs/engineer?utm=1" {
		t.Errorf("url = %q, want the sitemap loc with its query", jobs[0].URL)
	}
}

func TestSitemapLDJSONRegisteredAsHydratingBoard(t *testing.T) {
	src, ok := All(nil)["sitemapldjson"]
	if !ok {
		t.Fatal("All() missing sitemapldjson")
	}
	if _, ok := src.(HydratingSource); !ok {
		t.Fatal("sitemapldjson is not a HydratingSource")
	}
	if _, ok := src.(fullBoardListing); !ok {
		t.Fatal("sitemapldjson does not claim fullBoardListing, so a posting that left the sitemap stays open")
	}
	// An empty sitemap is also what a site regenerating its own answers.
	if _, ok := src.(emptyBoardListing); ok {
		t.Fatal("sitemapldjson claims emptyBoardListing")
	}
	// A sitemap can belong to an employer, an ATS tenant or a job board, so the adapter
	// says nothing about where a posting came from — and an `ats` label would put a job
	// board's postings behind the "originals only" filter.
	if kind := ProviderKind(All(nil), "sitemapldjson"); kind != KindOther {
		t.Fatalf("ProviderKind = %q, want %q", kind, KindOther)
	}
}

func TestURLMatchesPattern(t *testing.T) {
	const raw = "https://jobs.example.com/jobs/engineer"
	cases := []struct {
		pattern string
		want    bool
	}{
		{"", true},
		{"/jobs/", true},
		{"/products/", false},
		{"*/jobs/*", true},
		{"https://jobs.example.com/jobs/*", true},
		{"https://other.example.com/*", false},
		{"*/engineer", true},
		{"*/missing", false},
	}
	if !urlMatchesPattern("https://engineering.example.com/jobs/senior-engineer", "*engineer") {
		t.Error("urlMatchesPattern(*engineer) missed a later engineer after an earlier prefix")
	}
	for _, tc := range cases {
		if got := urlMatchesPattern(raw, tc.pattern); got != tc.want {
			t.Errorf("urlMatchesPattern(%q) = %v, want %v", tc.pattern, got, tc.want)
		}
	}
}

type errSentinel string

func (e errSentinel) Error() string { return string(e) }

// A board that listed new pages and read none of them is broken, not quiet; a page that answered
// (even "gone") or a listing with nothing new keeps the board healthy.
func TestSitemapLDJSONFailsABoardThatReadNoneOfItsNewPages(t *testing.T) {
	a, b := "https://jobs.example.com/jobs/a", "https://jobs.example.com/jobs/b"
	gone := &StatusError{Method: "GET", Code: 404, URL: b}
	page := sitemapLDJSONPage("Role", "Co", "desc", `"FULL_TIME"`)
	for _, tc := range []struct {
		name     string
		fake     *routedHTTP
		wantErr  bool
		wantRead int
		wantLeft int
	}{
		{"every page unanswered", (&routedHTTP{}).route("sitemap.xml", sitemapLDJSONURLSet(a, b)).
			routeErr("/jobs/", errSentinel("refused")), true, 0, 0},
		{"one page answered", (&routedHTTP{}).route("sitemap.xml", sitemapLDJSONURLSet(a, b)).
			routeErr(b, errSentinel("refused")).route(a, page), false, 1, 1},
		{"every page gone", (&routedHTTP{}).route("sitemap.xml", sitemapLDJSONURLSet(a, b)).
			routeErr("/jobs/", gone), false, 0, 0},
		{"nothing listed", (&routedHTTP{}).route("sitemap.xml", sitemapLDJSONURLSet()), false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobs, err := (sitemapldjson{http: tc.fake, maxNew: 5}).FetchNew(
				context.Background(),
				CompanyEntry{Company: "Co", Board: "https://jobs.example.com/sitemap.xml"},
				func(string) bool { return false },
			)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}
			if read, left := readPostings(jobs), unreadableMarkers(jobs); len(read) != tc.wantRead || len(left) != tc.wantLeft {
				t.Errorf("read %d and left %d, want %d and %d", len(read), len(left), tc.wantRead, tc.wantLeft)
			}
		})
	}
}
