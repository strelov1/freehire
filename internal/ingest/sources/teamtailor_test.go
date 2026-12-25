package sources

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatalf("parse url %q: %v", s, err)
	}
	return u
}

// ttListingHTML builds a Teamtailor listing page linking each given job URL.
func ttListingHTML(jobURLs ...string) string {
	var b strings.Builder
	b.WriteString(`<html><body><ul class="jobs">`)
	for _, u := range jobURLs {
		b.WriteString(`<li><a href="` + u + `">A job</a></li>`)
	}
	b.WriteString(`</ul></body></html>`)
	return b.String()
}

// ttDetailHTML builds a job page carrying a JobPosting ld+json block.
func ttDetailHTML(title, encodedDescription, datePosted, locality, country, locationType string) string {
	return `<html><head><script type="application/ld+json">` +
		`{"@context":"http://schema.org/","@type":"JobPosting",` +
		`"title":"` + title + `",` +
		`"description":"` + encodedDescription + `",` +
		`"datePosted":"` + datePosted + `",` +
		`"jobLocationType":"` + locationType + `",` +
		`"jobLocation":[{"@type":"Place","address":{"addressLocality":"` + locality + `","addressCountry":"` + country + `"}}]}` +
		`</script></head><body></body></html>`
}

func TestTTJobLinks(t *testing.T) {
	h := `<html><body>
		<a href="https://jobs.acme.com/jobs/12345-cloud-engineer">Cloud Engineer</a>
		<a href="https://jobs.acme.com/jobs/12345-cloud-engineer">Apply now</a>
		<a href="https://jobs.acme.com/jobs/678-designer">Designer</a>
		<a href="https://jobs.acme.com/departments">Departments</a>
		<a href="https://jobs.acme.com/jobs/connect">Connect</a>
	</body></html>`
	base := mustURL(t, "https://jobs.acme.com/jobs?page=1")
	got := ttJobLinks(base, parseHTML(t, h))
	want := []string{
		"https://jobs.acme.com/jobs/12345-cloud-engineer",
		"https://jobs.acme.com/jobs/678-designer",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ttJobLinks() = %v, want %v", got, want)
	}
}

func TestTTJobLinksResolvesRelativeHrefs(t *testing.T) {
	// A board that emits relative hrefs must still yield absolute, fetchable URLs —
	// otherwise the detail GET fails on a bare path and the posting silently drops.
	h := `<html><body>
		<a href="/jobs/12345-engineer">Engineer</a>
		<a href="https://jobs.acme.com/jobs/678-designer">Designer</a>
	</body></html>`
	base := mustURL(t, "https://jobs.acme.com/jobs?page=1")
	got := ttJobLinks(base, parseHTML(t, h))
	want := []string{
		"https://jobs.acme.com/jobs/12345-engineer",
		"https://jobs.acme.com/jobs/678-designer",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ttJobLinks() = %v, want %v", got, want)
	}
}

func TestTTJobLinksEmpty(t *testing.T) {
	h := `<html><body><a href="https://jobs.acme.com/departments">x</a></body></html>`
	base := mustURL(t, "https://jobs.acme.com/jobs?page=1")
	if got := ttJobLinks(base, parseHTML(t, h)); len(got) != 0 {
		t.Errorf("ttJobLinks() = %v, want empty", got)
	}
}

func TestTTJobPosting(t *testing.T) {
	h := `<html><head>
		<script type="application/ld+json">{"@type":"WebSite","name":"Careers"}</script>
		<script type="application/ld+json">{"@context":"http://schema.org/","@type":"JobPosting","title":"Cloud Engineer","description":"&lt;p&gt;Build it.&lt;/p&gt;","datePosted":"2026-06-08T00:00:00+02:00","employmentType":"FULL_TIME","jobLocationType":"TELECOMMUTE","jobLocation":[{"@type":"Place","address":{"addressLocality":"Stockholm","addressCountry":"SE"}}]}</script>
	</head><body></body></html>`
	p, ok := ttJobPosting(parseHTML(t, h))
	if !ok {
		t.Fatal("ttJobPosting() ok = false, want true")
	}
	if p.Title != "Cloud Engineer" {
		t.Errorf("Title = %q", p.Title)
	}
	if p.DatePosted != "2026-06-08T00:00:00+02:00" {
		t.Errorf("DatePosted = %q", p.DatePosted)
	}
	if p.Description != "&lt;p&gt;Build it.&lt;/p&gt;" {
		t.Errorf("Description = %q (want still HTML-encoded)", p.Description)
	}
	if p.JobLocationType != "TELECOMMUTE" {
		t.Errorf("JobLocationType = %q", p.JobLocationType)
	}
	if len(p.JobLocation) != 1 || p.JobLocation[0].Address.AddressLocality != "Stockholm" ||
		p.JobLocation[0].Address.AddressCountry != "SE" {
		t.Errorf("JobLocation = %+v", p.JobLocation)
	}
}

func TestTTJobPostingAbsent(t *testing.T) {
	h := `<html><head><script type="application/ld+json">{"@type":"WebSite"}</script></head></html>`
	if _, ok := ttJobPosting(parseHTML(t, h)); ok {
		t.Error("ttJobPosting() ok = true, want false when no JobPosting present")
	}
}

func TestTeamtailorProvider(t *testing.T) {
	if got := NewTeamtailor(nil).Provider(); got != "teamtailor" {
		t.Errorf("Provider() = %q, want %q", got, "teamtailor")
	}
}

func TestTTJobID(t *testing.T) {
	cases := map[string]string{
		"https://jobs.tibber.com/jobs/7860742-cloud-platform-engineer": "7860742",
		"https://careers.normative.io/jobs/678-designer":               "678",
		"https://jobs.tibber.com/jobs/12345":                           "12345",
		"https://jobs.tibber.com/jobs/connect":                         "",
	}
	for u, want := range cases {
		if got := ttJobID(u); got != want {
			t.Errorf("ttJobID(%q) = %q, want %q", u, got, want)
		}
	}
}

func TestTeamtailorFetchListingThenDetailAndMaps(t *testing.T) {
	jobURL := "https://jobs.tibber.com/jobs/7860742-cloud-platform-engineer"
	detail := ttDetailHTML(
		"Cloud Platform Engineer",
		"&lt;p&gt;Build &lt;b&gt;it&lt;/b&gt;.&lt;/p&gt;&lt;script&gt;alert(1)&lt;/script&gt;",
		"2026-06-08T00:00:00+02:00", "Stockholm", "SE", "")
	fake := (&routedHTTP{}).
		route("page=1", ttListingHTML(jobURL)).
		route("page=2", ttListingHTML()).
		route("/jobs/7860742", detail)

	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Tibber", Provider: "teamtailor", Board: "jobs.tibber.com",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "7860742" {
		t.Errorf("ExternalID = %q, want 7860742", j.ExternalID)
	}
	if j.URL != jobURL {
		t.Errorf("URL = %q, want %q", j.URL, jobURL)
	}
	if j.Title != "Cloud Platform Engineer" {
		t.Errorf("Title = %q", j.Title)
	}
	if j.Company != "Tibber" {
		t.Errorf("Company = %q", j.Company)
	}
	if j.Location != "Stockholm, SE" {
		t.Errorf("Location = %q, want %q", j.Location, "Stockholm, SE")
	}
	if strings.Contains(j.Description, "<script>") ||
		!strings.Contains(j.Description, "<p>") || !strings.Contains(j.Description, "<b>it</b>") {
		t.Errorf("Description not unescaped/sanitized: %q", j.Description)
	}
	if j.PostedAt == nil || !j.PostedAt.Equal(time.Date(2026, 6, 7, 22, 0, 0, 0, time.UTC)) {
		t.Errorf("PostedAt = %v, want 2026-06-08T00:00:00+02:00", j.PostedAt)
	}
}

func TestTeamtailorPaginatesUntilEmpty(t *testing.T) {
	d := ttDetailHTML("Role", "&lt;p&gt;x&lt;/p&gt;", "2026-06-08T00:00:00+02:00", "Berlin", "DE", "")
	fake := (&routedHTTP{}).
		route("page=1", ttListingHTML("https://b/jobs/1-a", "https://b/jobs/2-b")).
		route("page=2", ttListingHTML("https://b/jobs/3-c")).
		route("page=3", ttListingHTML()).
		route("/jobs/1", d).route("/jobs/2", d).route("/jobs/3", d)

	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3 (two pages enumerated)", len(jobs))
	}
}

// Repeated non-empty listing pages fail early; they never prove completeness.
func TestTeamtailorFetchFailsWhenAPageRepeatsAnEarlierLink(t *testing.T) {
	d := ttDetailHTML("Role", "&lt;p&gt;x&lt;/p&gt;", "2026-06-08T00:00:00+02:00", "Oslo", "NO", "")
	fake := (&routedHTTP{}).
		route("/jobs?page", ttListingHTML("https://b/jobs/1-a")). // every page returns the same link
		route("/jobs/1", d)

	_, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err == nil {
		t.Fatal("Fetch succeeded despite every page repeating the same link — a repeated non-empty page must not be treated as the board's natural end")
	}
	if fake.calls != 4 {
		t.Fatalf("requests = %d, want three listing pages and one look at jobs.rss", fake.calls)
	}
}

// A page whose links are all already-seen duplicates (a sort tie spanning a page boundary,
// for instance) must not end the walk early: only a genuinely empty page proves the board's
// end. If the walk stopped on "no new links" rather than "the raw page has no links", it
// would end at page 2 and never reach page 3's genuinely new posting.
func TestTeamtailorFetchReachesAPostingPastADuplicateOnlyPage(t *testing.T) {
	d := ttDetailHTML("Role", "&lt;p&gt;x&lt;/p&gt;", "2026-06-08T00:00:00+02:00", "Berlin", "DE", "")
	fake := (&routedHTTP{}).
		route("page=1", ttListingHTML("https://b/jobs/1-a")).
		route("page=2", ttListingHTML("https://b/jobs/1-a")). // same link again: duplicate-only page
		route("page=3", ttListingHTML("https://b/jobs/2-b")). // a genuinely new link
		route("page=4", ttListingHTML()).
		route("/jobs/1", d).route("/jobs/2", d)

	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (the walk must not stop at the duplicate-only page 2)", len(jobs))
	}
}

// A board whose page chrome links a posting on EVERY page (an FAQ answer pointing at the
// open-application role) must still end where its job list does. Measured 2026-11-01: on
// weroad, platsa and d-tec the past-the-end page carries no jobs_list_container, only that
// chrome link, so the walk read every page as non-empty and failed at the ceiling on every
// crawl — 74 boards on prod.
func TestTeamtailorFetchEndsWhereTheJobListDoes(t *testing.T) {
	d := ttDetailHTML("Role", "&lt;p&gt;x&lt;/p&gt;", "2026-06-08T00:00:00+02:00", "Milan", "IT", "")
	chrome := `<div class="prose"><a href="https://b/jobs/9-open-application">Apply anyway</a></div>`
	fake := (&routedHTTP{}).
		route("page=1", `<html><body><ul id="jobs_list_container"><li><a href="https://b/jobs/1-a">A</a></li></ul>`+chrome+`</body></html>`).
		route("/jobs?page", `<html><body>`+chrome+`</body></html>`).
		route("/jobs/1", d).route("/jobs/9", d)

	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "1" {
		t.Fatalf("got %+v, want only posting 1 from the job list", jobs)
	}
}

// A later-page listing failure must fail the whole crawl, not return the pages gathered so
// far — this is the fullBoardListing bar (source.go), and the exact assumption that let a
// real board (tantor.teamtailor.com, live-probed 2026-09) get silently truncated at
// ttMaxPages before this change.
func TestTeamtailorFetchFailsOnALaterPageError(t *testing.T) {
	fake := (&routedHTTP{}).
		route("page=1", ttListingHTML("https://b/jobs/1-a")).
		routeErr("page=2", errors.New("boom"))

	if _, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"}); err == nil {
		t.Fatal("Fetch succeeded despite page 2 failing — a later-page failure must not be treated as the board's natural end")
	}
}

// ttEndlessListingFake serves a fresh, never-empty listing page for any page requested, so
// the walk can only stop by reaching ttMaxPages — mirrors taleo_test.go's taleoEndlessFake
// for the shared "the cap must not be a silent success" contract.
type ttEndlessListingFake struct{ calls int }

func (f *ttEndlessListingFake) GetHTML(_ context.Context, rawURL string) (*html.Node, error) {
	f.calls++
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	body := ttListingHTML(fmt.Sprintf("https://b/jobs/%s-x", u.Query().Get("page")))
	return html.Parse(strings.NewReader(body))
}

// GetXML is never reached: the listing walk fails at the cap before any feed request.
func (f *ttEndlessListingFake) GetXML(_ context.Context, u string, _ any) error {
	return fmt.Errorf("unexpected feed request %s", u)
}

// A listing still yielding new links past ttMaxPages is a truncated walk, not a genuinely
// exhausted one, and must fail rather than silently return the links gathered so far — the
// same partial-success shape that forced freehire#2337's revert.
func TestTeamtailorFetchFailsWhenListingExceedsThePageCap(t *testing.T) {
	fake := &ttEndlessListingFake{}

	_, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err == nil {
		t.Fatal("Fetch succeeded despite the listing still yielding new links past ttMaxPages — a truncated walk must not be returned as a partial success")
	}
	if fake.calls != ttMaxPages {
		t.Errorf("calls = %d, want exactly %d (one per page up to the cap)", fake.calls, ttMaxPages)
	}
}

func TestTeamtailorIsFullBoardListing(t *testing.T) {
	if !FullBoardListingProviders(All(nil))["teamtailor"] {
		t.Error("FullBoardListingProviders(All(nil)) should include teamtailor")
	}
}

func TestTeamtailorRemoteFromLocationType(t *testing.T) {
	jobURL := "https://b/jobs/9-remote-role"
	d := ttDetailHTML("Backend Engineer", "&lt;p&gt;x&lt;/p&gt;", "2026-06-08T00:00:00+02:00", "", "", "TELECOMMUTE")
	fake := (&routedHTTP{}).
		route("page=1", ttListingHTML(jobURL)).route("page=2", ttListingHTML()).
		route("/jobs/9", d)
	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || !jobs[0].Remote {
		t.Fatalf("want one remote job, got %+v", jobs)
	}
}

func TestTeamtailorRemoteIgnoresTitle(t *testing.T) {
	jobURL := "https://b/jobs/9-remote-sensing-engineer"
	// jobLocationType empty + "Remote" only in the title must NOT flag remote: jobLocationType
	// is the authoritative signal, isRemote(location) the fallback — never the title.
	d := ttDetailHTML("Remote Sensing Engineer", "&lt;p&gt;x&lt;/p&gt;", "2026-06-08T00:00:00+02:00", "Berlin", "DE", "")
	fake := (&routedHTTP{}).
		route("page=1", ttListingHTML(jobURL)).route("page=2", ttListingHTML()).
		route("/jobs/9", d)
	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Remote {
		t.Fatalf("title-only 'Remote' must not flag remote, got %+v", jobs)
	}
}

func TestTeamtailorFailedDetailDropsOnlyThatPosting(t *testing.T) {
	d := ttDetailHTML("Kept", "&lt;p&gt;x&lt;/p&gt;", "2026-06-08T00:00:00+02:00", "Paris", "FR", "")
	// No route for /jobs/222 → GetHTML errors → that posting drops.
	fake := (&routedHTTP{}).
		route("page=1", ttListingHTML("https://b/jobs/111-kept", "https://b/jobs/222-dropped")).
		route("page=2", ttListingHTML()).
		route("/jobs/111", d)

	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "111" {
		t.Fatalf("got %v, want only the kept posting", jobs)
	}
}

func TestTeamtailorRegisteredInAll(t *testing.T) {
	s, ok := All(nil)["teamtailor"]
	if !ok {
		t.Fatal("All() missing provider teamtailor")
	}
	if s.Provider() != "teamtailor" {
		t.Errorf("All()[teamtailor].Provider() = %q", s.Provider())
	}
}

// ttRootListingHTTP models a Teamtailor site that disables /jobs (404) and renders its
// listing on the root instead: /jobs?page=N → 404, /?page=1 → one job, /?page=2 → empty.
type ttRootListingHTTP struct {
	jobURL, detail string
}

func (h ttRootListingHTTP) GetHTML(_ context.Context, u string) (*html.Node, error) {
	switch {
	case strings.Contains(u, "/jobs?page="):
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	case strings.Contains(u, "/jobs/"): // detail page
		return html.Parse(strings.NewReader(h.detail))
	case strings.Contains(u, "/?page=1"):
		return html.Parse(strings.NewReader(ttListingHTML(h.jobURL)))
	default: // /?page=2 and beyond → empty listing ends enumeration
		return html.Parse(strings.NewReader(ttListingHTML()))
	}
}

// GetXML answers jobs.rss with a 404, as jobs.proxify.io does live (2026-10-18).
func (h ttRootListingHTTP) GetXML(_ context.Context, u string, _ any) error {
	return &StatusError{Method: "GET", Code: 404, URL: u}
}

func TestTeamtailorFallsBackToRootListingWhenJobsPath404s(t *testing.T) {
	jobURL := "https://jobs.proxify.io/jobs/8024669-enterprise-account-executive"
	d := ttDetailHTML("Enterprise Account Executive", "&lt;p&gt;x&lt;/p&gt;",
		"2026-07-06T00:00:00+02:00", "Stockholm", "SE", "")
	fake := ttRootListingHTTP{jobURL: jobURL, detail: d}

	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Proxify", Board: "jobs.proxify.io",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "8024669" {
		t.Fatalf("got %v, want the one root-listed posting", jobs)
	}
}

type ttGoneListingHTTP struct {
	jobsCode int
	rootCode int
}

func (h ttGoneListingHTTP) GetHTML(_ context.Context, u string) (*html.Node, error) {
	code := h.rootCode
	if strings.Contains(u, "/jobs?page=") {
		code = h.jobsCode
	}
	return nil, &StatusError{Method: "GET", Code: code, URL: u}
}

func (ttGoneListingHTTP) GetXML(context.Context, string, any) error { return nil }

func TestTeamtailorOnlyReportsBoardGoneWhenBothListingPaths404(t *testing.T) {
	_, err := NewTeamtailor(ttGoneListingHTTP{jobsCode: 404, rootCode: 404}).(teamtailor).
		jobURLs(context.Background(), CompanyEntry{Board: "jobs.example.com"})
	if !errors.Is(err, ErrBoardGone) {
		t.Fatalf("jobURLs error = %v, want ErrBoardGone", err)
	}
}

func TestTeamtailorFallbackFailuresRemainOrdinaryErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		jobsCode int
		rootCode int
	}{
		{name: "jobs forbidden", jobsCode: 403, rootCode: 404},
		{name: "root rate limited", jobsCode: 404, rootCode: 429},
		{name: "root server failure", jobsCode: 404, rootCode: 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewTeamtailor(ttGoneListingHTTP{jobsCode: tc.jobsCode, rootCode: tc.rootCode}).(teamtailor).
				jobURLs(context.Background(), CompanyEntry{Board: "jobs.example.com"})
			if err == nil || errors.Is(err, ErrBoardGone) {
				t.Fatalf("jobURLs error = %v, want ordinary failure", err)
			}
		})
	}
}

func TestTeamtailorEmptyListingYieldsNoJobsNoError(t *testing.T) {
	fake := (&routedHTTP{}).route("page=1", ttListingHTML())
	jobs, err := NewTeamtailor(fake).Fetch(context.Background(), CompanyEntry{Board: "b"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("got %d jobs, want 0", len(jobs))
	}
}

// ttUnpaginatedHTTP is an employer's own page that serves the same listing for every ?page=N, with a
// jobs.rss that does paginate, two postings at a time.
type ttUnpaginatedHTTP struct {
	listing string
	feed    []string // the feed's <item> elements
	feedErr error
	// sameFeed makes the feed ignore offset, as a redirect that drops the query does.
	sameFeed bool
}

func (h ttUnpaginatedHTTP) GetHTML(_ context.Context, u string) (*html.Node, error) {
	if !strings.Contains(u, "?page=") {
		return nil, fmt.Errorf("unexpected job page request %s", u)
	}
	return html.Parse(strings.NewReader(h.listing))
}

func (h ttUnpaginatedHTTP) GetXML(_ context.Context, u string, v any) error {
	if h.feedErr != nil {
		return h.feedErr
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return err
	}
	offset, err := strconv.Atoi(parsed.Query().Get("offset"))
	if err != nil {
		return err
	}
	if h.sameFeed {
		offset = 0
	}
	rest := h.feed[min(offset, len(h.feed)):]
	items := strings.Join(rest[:min(2, len(rest))], "")
	return xml.Unmarshal([]byte("<rss><channel>"+items+"</channel></rss>"), v)
}

func ttUnpaginatedSite(t *testing.T) ttUnpaginatedHTTP {
	t.Helper()
	listing, err := os.ReadFile("testdata/teamtailor/unpaginated_listing.html")
	if err != nil {
		t.Fatal(err)
	}
	rss, err := os.ReadFile("testdata/teamtailor/jobs.rss")
	if err != nil {
		t.Fatal(err)
	}
	var feed struct {
		Items []struct {
			Inner string `xml:",innerxml"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(rss, &feed); err != nil {
		t.Fatal(err)
	}
	site := ttUnpaginatedHTTP{listing: string(listing)}
	for _, it := range feed.Items {
		site.feed = append(site.feed, "<item>"+it.Inner+"</item>")
	}
	return site
}

func TestTeamtailorReadsAnUnpaginatedSiteFromItsFeed(t *testing.T) {
	src := NewTeamtailor(ttUnpaginatedSite(t)).(HydratingSource)
	entry := CompanyEntry{Company: "Example", Board: "careers.example.com"}
	fetched, err := src.Fetch(context.Background(), entry)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(fetched) != 3 {
		t.Fatalf("got %d postings, want the 2 the page names and the one only the feed does", len(fetched))
	}
	posted := fetched[0].PostedAt
	if posted == nil || !posted.Equal(time.Date(2026, 11, 17, 22, 2, 23, 0, time.UTC)) {
		t.Errorf("PostedAt = %v, want 2026-11-17 17:02:23 -0500", posted)
	}
	want := Job{
		ExternalID: "600058", URL: "https://careers.example.com/jobs/600058-appointment-setter",
		Title: "Appointment Setter", Company: "Example", Location: "Montreal, Canada",
		Description: "<p>Book <b>meetings</b> for the sales team.</p>", Remote: true, WorkMode: "remote", PostedAt: posted,
	}
	if !reflect.DeepEqual(fetched[0], want) {
		t.Errorf("got %+v, want %+v", fetched[0], want)
	}
	if j := fetched[2]; j.ExternalID != "172901" || j.Location != "" || j.Remote || j.WorkMode != "onsite" {
		t.Errorf("a posting without a location = %+v", j)
	}

	// A known posting is a refresh by identity, as on a board that paginates.
	hydrated, err := src.FetchNew(context.Background(), entry, func(id string) bool { return id == want.ExternalID })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	fetched[0] = Job{ExternalID: want.ExternalID, URL: want.URL, Company: "Example", SeenRefresh: true}
	if !reflect.DeepEqual(hydrated, fetched) {
		t.Errorf("FetchNew = %+v, want %+v", hydrated, fetched)
	}
}

func TestTeamtailorUnpaginatedSiteFailsWhenItsFeedIsNotTheBoard(t *testing.T) {
	for name, change := range map[string]func(*ttUnpaginatedHTTP){
		"the page names a posting the feed does not": func(h *ttUnpaginatedHTTP) { h.feed = h.feed[:1] },
		"the feed ignores offset":                    func(h *ttUnpaginatedHTTP) { h.sameFeed = true },
		"the feed has a posting without a title": func(h *ttUnpaginatedHTTP) {
			h.feed = append(h.feed, "<item><link>https://careers.example.com/jobs/999-more</link></item>")
		},
		"the feed is empty": func(h *ttUnpaginatedHTTP) { h.feed = nil },
		"no feed":           func(h *ttUnpaginatedHTTP) { h.feedErr = &StatusError{Method: "GET", Code: 404} },
	} {
		t.Run(name, func(t *testing.T) {
			site := ttUnpaginatedSite(t)
			change(&site)
			jobs, err := NewTeamtailor(site).Fetch(context.Background(), CompanyEntry{Board: "careers.example.com"})
			if !errors.Is(err, errTTRepeatedPage) || jobs != nil {
				t.Fatalf("jobs=%d err=%v, want the unproven listing to fail", len(jobs), err)
			}
		})
	}
}
