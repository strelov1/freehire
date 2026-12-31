package sources

import (
	"context"
	"encoding/xml"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/html"
)

// The fixtures are trimmed from live AgileOne boards fetched on 2026-12-28: the sitemap and
// posting 152 of agileoneqnity, postings 196 (hybrid) and 206 (remote) of agileoneregeneron,
// and agileoneyahoo's sitemap, which is what a board with no openings serves.

const (
	curatelyRoot    = "https://agileoneqnity.curately.ai/"
	curatelySitemap = curatelyRoot + "sitemap.xml"
	curatelyJob148  = curatelyRoot + "jobs/148-lead-technician-technical-service-schaumburg-il/apply"
	curatelyJob152  = curatelyRoot + "jobs/152-associate-customer-service-representative-marlborough-ma/apply"

	curatelyOnSite = `{"@context":"https://schema.org","@type":"JobPosting",
		"datePosted":"2026-12-17T16:52:00.390Z","title":"Associate Customer Service Representative",
		"description":"<div><strong>Job Summary</strong></div><div>We are seeking a representative.</div>",
		"hiringOrganization":{"@type":"Organization","name":"Qnity"},
		"employmentType":["FULL_TIME","CONTRACTOR"],"validThrough":"2020-01-03T00:00:00.000Z",
		"jobLocation":{"@type":"Place","address":{"@type":"PostalAddress","addressCountry":"US",
			"addressLocality":"Marlborough","addressRegion":"MA","postalCode":"01752"}},
		"baseSalary":{"@type":"MonetaryAmount","currency":"USD","value":{"@type":"QuantitativeValue",
			"minValue":16,"maxValue":25.19,"unitText":"HOUR"}}}`

	curatelyRemote = `{"@context":"https://schema.org","@type":"JobPosting",
		"datePosted":"2026-11-02T09:00:00.000Z","title":"Temporary Clinical Data Manager",
		"description":"<div>Manage clinical data.</div>",
		"hiringOrganization":{"@type":"Organization","name":"Regeneron"},
		"employmentType":["FULL_TIME"],"jobLocationType":"TELECOMMUTE",
		"applicantLocationRequirements":{"@type":"Country","name":"US"}}`
)

func curatelyURLSet(locs ...string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, loc := range locs {
		b.WriteString("<url><loc>" + loc + "</loc></url>")
	}
	b.WriteString("</urlset>")
	return b.String()
}

// curatelyPage is a posting page: the work-mode badge and the JobPosting block.
func curatelyPage(badge, ld string) string {
	return `<html><body><div class="inline-flex items-center border text-xs rounded-full">` + badge +
		`</div><script type="application/ld+json">` + ld + `</script></body></html>`
}

// curatelyFake serves fixed bodies by URL; an unknown URL is a 404.
type curatelyFake struct {
	pages map[string]string
	mu    sync.Mutex
	gets  []string
}

func (f *curatelyFake) GetXML(_ context.Context, u string, v any) error {
	body, ok := f.pages[u]
	if !ok {
		return &StatusError{Method: "GET", Code: 404, URL: u}
	}
	return xml.Unmarshal([]byte(body), v)
}

func (f *curatelyFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	return servePage(&f.mu, &f.gets, f.pages, u, 404)
}

func curatelyCrawl(f *curatelyFake, seen ...string) ([]Job, error) {
	return NewCurately(f).(HydratingSource).FetchNew(context.Background(),
		CompanyEntry{Company: "Qnity Electronics", Board: "agileoneqnity"},
		func(id string) bool { return slices.Contains(seen, id) })
}

func curatelyByID(t *testing.T, jobs []Job, id string) Job {
	t.Helper()
	for _, j := range jobs {
		if j.ExternalID == id {
			return j
		}
	}
	t.Fatalf("no job %s in %+v", id, jobs)
	return Job{}
}

func TestCuratelyReadsNewPostingsAndRefreshesSeenOnes(t *testing.T) {
	f := &curatelyFake{pages: map[string]string{
		curatelySitemap: curatelyURLSet(curatelyRoot, curatelyJob148, curatelyJob152),
		curatelyJob152:  curatelyPage("On-site", curatelyOnSite),
	}}
	jobs, err := curatelyCrawl(f, "148")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %+v", jobs)
	}
	if old := curatelyByID(t, jobs, "148"); !old.SeenRefresh || old.URL != curatelyJob148 {
		t.Errorf("seen posting = %+v", old)
	}
	if !slices.Equal(f.gets, []string{curatelyJob152}) {
		t.Errorf("pages read = %v, want only the new posting", f.gets)
	}

	job := curatelyByID(t, jobs, "152")
	if job.URL != curatelyJob152 || job.Title != "Associate Customer Service Representative" {
		t.Errorf("job = %q %q", job.URL, job.Title)
	}
	// The posting names the employer; the board's catalogue name is only the fallback.
	if job.Company != "Qnity" {
		t.Errorf("company = %q", job.Company)
	}
	if job.Location != "Marlborough, MA" || !slices.Equal(job.Countries, []string{"us"}) {
		t.Errorf("location = %q %v", job.Location, job.Countries)
	}
	if job.WorkMode != "onsite" || job.Remote {
		t.Errorf("work mode = %q remote=%v", job.WorkMode, job.Remote)
	}
	// A contract assignment that also states full-time hours is a contract.
	if job.EmploymentType != "contract" {
		t.Errorf("employment type = %q", job.EmploymentType)
	}
	if job.SalaryMin == nil || job.SalaryMax == nil || *job.SalaryMin != 16 || *job.SalaryMax != 25 ||
		job.SalaryCurrency != "USD" || job.SalaryPeriod != "hour" {
		t.Errorf("salary = %v-%v %s/%s", job.SalaryMin, job.SalaryMax, job.SalaryCurrency, job.SalaryPeriod)
	}
	if job.PostedAt == nil || job.PostedAt.Format("2006-01-02") != "2026-12-17" {
		t.Errorf("posted = %v", job.PostedAt)
	}
	// validThrough lies in the past on postings still taking applications, so it is no deadline.
	if job.ApplicationDeadline != nil {
		t.Errorf("deadline = %v", job.ApplicationDeadline)
	}
	if !strings.Contains(job.Description, "We are seeking a representative.") {
		t.Errorf("description = %q", job.Description)
	}
}

func TestCuratelyWorkMode(t *testing.T) {
	tests := []struct {
		badge, ld, mode string
		remote          bool
		countries       []string
	}{
		{"Remote", curatelyRemote, "remote", true, []string{"us"}},
		{"Hybrid", curatelyOnSite, "hybrid", false, []string{"us"}},
		// No badge: the posting's own TELECOMMUTE still says remote.
		{"Contract", curatelyRemote, "remote", true, []string{"us"}},
		{"Contract", curatelyOnSite, "", false, []string{"us"}},
	}
	for _, tc := range tests {
		f := &curatelyFake{pages: map[string]string{
			curatelySitemap: curatelyURLSet(curatelyRoot, curatelyJob152),
			curatelyJob152:  curatelyPage(tc.badge, tc.ld),
		}}
		jobs, err := curatelyCrawl(f)
		if err != nil {
			t.Fatal(err)
		}
		job := curatelyByID(t, jobs, "152")
		if job.WorkMode != tc.mode || job.Remote != tc.remote || !slices.Equal(job.Countries, tc.countries) {
			t.Errorf("badge %q: mode %q remote=%v countries %v", tc.badge, job.WorkMode, job.Remote, job.Countries)
		}
	}
}

// The posting states its own currency; a value that is no ISO code states no salary.
func TestCuratelySalaryCurrency(t *testing.T) {
	for stated, want := range map[string]string{"cad": "CAD", "$": "", "": ""} {
		ld := strings.Replace(curatelyOnSite, `"currency":"USD"`, `"currency":"`+stated+`"`, 1)
		f := &curatelyFake{pages: map[string]string{
			curatelySitemap: curatelyURLSet(curatelyRoot, curatelyJob152),
			curatelyJob152:  curatelyPage("On-site", ld),
		}}
		jobs, err := curatelyCrawl(f)
		if err != nil {
			t.Fatal(err)
		}
		job := curatelyByID(t, jobs, "152")
		if job.SalaryCurrency != want || (job.SalaryMin == nil) != (want == "") {
			t.Errorf("currency %q: salary = %v %q, want %q", stated, job.SalaryMin, job.SalaryCurrency, want)
		}
	}
}

func TestCuratelyDetailFailures(t *testing.T) {
	// 148 is gone (404) and drops; 152 is read.
	f := &curatelyFake{pages: map[string]string{
		curatelySitemap: curatelyURLSet(curatelyRoot, curatelyJob148, curatelyJob152),
		curatelyJob152:  curatelyPage("On-site", curatelyOnSite),
	}}
	jobs, err := curatelyCrawl(f)
	if err != nil || len(jobs) != 1 || jobs[0].ExternalID != "152" {
		t.Fatalf("gone posting: jobs = %+v, err = %v", jobs, err)
	}

	// A page without a JobPosting states nothing, so the posting is left for a later run.
	f.pages[curatelyJob148] = "<html><body>Something went wrong</body></html>"
	jobs, err = curatelyCrawl(f)
	if err != nil {
		t.Fatal(err)
	}
	if left := curatelyByID(t, jobs, "148"); !left.Unreadable || !left.Deferred {
		t.Errorf("unreadable posting = %+v", left)
	}

	// A crawl that reads none of what it listed is broken.
	f.pages[curatelyJob152] = f.pages[curatelyJob148]
	if jobs, err := curatelyCrawl(f); err == nil {
		t.Errorf("no page readable: jobs = %+v, want an error", jobs)
	}
}

func TestCuratelyListing(t *testing.T) {
	const noJobs = `<button role="tab">All jobs<!-- --> · 0</button>`
	tests := []struct {
		name, sitemap, home string
		wantErr             bool
	}{
		{"an empty board names only itself and counts no jobs", curatelyURLSet(curatelyRoot), noJobs, false},
		{"the home page counts jobs the sitemap lacks", curatelyURLSet(curatelyRoot), `<button>All jobs<!-- --> · 6</button>`, true},
		{"the home page counts nothing", curatelyURLSet(curatelyRoot), `<p>Something went wrong</p>`, true},
		{"the home page does not answer", curatelyURLSet(curatelyRoot), "", true},
		{"no URL at all", curatelyURLSet(), noJobs, true},
		{"a page that is no posting", curatelyURLSet(curatelyRoot, curatelyRoot+"about"), noJobs, true},
		{"such a page beside a posting", curatelyURLSet(curatelyRoot, curatelyJob152, curatelyRoot+"about"), noJobs, true},
		{"a posting address in a new shape", curatelyURLSet(curatelyRoot, curatelyJob152, curatelyRoot+"en/jobs/153-nurse/apply"), noJobs, true},
		{"an address that does not parse", curatelyURLSet(curatelyRoot, curatelyJob152, curatelyRoot+"jobs/153-100%-remote/apply"), noJobs, true},
		{"another board's sitemap", curatelyURLSet("https://dupont.curately.ai/"), noJobs, true},
		{"a sitemap index", `<sitemapindex><sitemap><loc>` + curatelyRoot + `s1.xml</loc></sitemap></sitemapindex>`, noJobs, true},
		{"not a sitemap", `<error><url><loc>` + curatelyRoot + `</loc></url></error>`, noJobs, true},
	}
	for _, tc := range tests {
		pages := map[string]string{
			curatelySitemap: tc.sitemap,
			curatelyJob152:  curatelyPage("On-site", curatelyOnSite),
		}
		if tc.home != "" {
			pages[curatelyRoot] = tc.home
		}
		jobs, err := curatelyCrawl(&curatelyFake{pages: pages})
		if tc.wantErr && err == nil {
			t.Errorf("%s: jobs = %+v, want an error", tc.name, jobs)
		}
		if !tc.wantErr && (err != nil || len(jobs) != 0) {
			t.Errorf("%s: jobs = %+v, err = %v", tc.name, jobs, err)
		}
	}
}

// A title can slug to nothing, or to a name holding a slash; both are still postings.
func TestCuratelyOddSlugs(t *testing.T) {
	empty, slash := curatelyRoot+"jobs/153-/apply", curatelyRoot+"jobs/154-hr%2Fpayroll-lead/apply"
	f := &curatelyFake{pages: map[string]string{
		curatelySitemap: curatelyURLSet(curatelyRoot, empty, slash),
		empty:           curatelyPage("On-site", curatelyOnSite),
		slash:           curatelyPage("On-site", curatelyOnSite),
	}}
	jobs, err := curatelyCrawl(f)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
	if got := curatelyByID(t, jobs, "154"); got.URL != slash {
		t.Errorf("url = %q", got.URL)
	}
}

func TestCuratelyBoard(t *testing.T) {
	gone := &curatelyFake{pages: map[string]string{}}
	if _, err := curatelyCrawl(gone); !errors.Is(err, ErrBoardGone) {
		t.Errorf("a board that answers 404: err = %v, want ErrBoardGone", err)
	}
	f := &curatelyFake{pages: map[string]string{}}
	for _, board := range []string{"", "a.b", "evil.example/x", "-x"} {
		if _, err := NewCurately(f).Fetch(context.Background(), CompanyEntry{Board: board}); err == nil {
			t.Errorf("board %q accepted", board)
		}
	}
}
