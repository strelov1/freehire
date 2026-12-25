package sources

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// shineFake serves the real fixtures (fetched 2026-10-25): the sitemap index trimmed to one job
// sitemap and a blog sitemap, that job sitemap trimmed to five postings, and one posting page
// trimmed to its JobPosting. A posting with no page fixture answers 404, as a gone posting does.
type shineFake struct {
	pageErr error
	sitemap string // replaces the job sitemap's fixture

	mu    sync.Mutex
	xmls  []string
	pages []string
}

const shinePageID = "19513074"

func (f *shineFake) GetXML(_ context.Context, u string, v any) error {
	f.mu.Lock()
	f.xmls = append(f.xmls, u)
	f.mu.Unlock()
	files := map[string]string{
		shineSitemapIndex: "testdata/shine/sitemap-index.xml",
		shineBaseURL + "/sitemaps/all_jd_22_sitemap.xml": "testdata/shine/all_jd_22.xml",
	}
	path, ok := files[u]
	if !ok {
		return fmt.Errorf("shineFake: no sitemap %s", u)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if f.sitemap != "" && u != shineSitemapIndex {
		raw = []byte(f.sitemap)
	}
	return xml.Unmarshal(raw, v)
}

func (f *shineFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.pages = append(f.pages, u)
	f.mu.Unlock()
	if f.pageErr != nil {
		return nil, f.pageErr
	}
	if !strings.HasSuffix(u, "/"+shinePageID) {
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	}
	raw, err := os.ReadFile("testdata/shine/page.html")
	if err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(string(raw)))
}

// newTestShine runs on the day the fixtures were fetched, when all five postings were fresh.
func newTestShine(f *shineFake) shine {
	s := NewShine(f).(shine)
	s.limiter = noWait{}
	s.now = func() time.Time { return time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC) }
	return s
}

// shineTurn is the start of the run, from day on, in which the rotation reads id's page.
func shineTurn(t *testing.T, id int64, day time.Time) time.Time {
	t.Helper()
	for at := day; at.Before(day.Add(shineRotation)); at = at.Add(shineRunEvery) {
		if (shinePosting{id: id}).due(at, shineRotation) {
			return at
		}
	}
	t.Fatalf("posting %d has no turn within the rotation", id)
	return time.Time{}
}

func TestShineHydratesNewPostingsNewestFirst(t *testing.T) {
	f := &shineFake{}
	jobs, err := newTestShine(f).FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id == "19825107" })
	if err != nil {
		t.Fatal(err)
	}
	// Only the job sitemap is read, never the blog one.
	if !slices.Equal(f.xmls, []string{shineSitemapIndex, shineBaseURL + "/sitemaps/all_jd_22_sitemap.xml"}) {
		t.Errorf("sitemaps read = %v", f.xmls)
	}
	// Four unseen postings are read; three answer 404 (gone) and are not stored.
	if len(f.pages) != 4 {
		t.Errorf("read %d pages, want 4", len(f.pages))
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	// The one read comes first, though the stored one is newer: a run may be cut short in its writes.
	if len(jobs) != 2 || jobs[0].ExternalID != shinePageID || !byID["19825107"].SeenRefresh {
		t.Fatalf("jobs = %+v, want one read, then the stored posting refreshed", jobs)
	}
	j := byID[shinePageID]
	if j.Title != "Java Developer - Solution Design & Implementation" || j.Company != "CrossRoad Solution" {
		t.Errorf("title/company = %q / %q", j.Title, j.Company)
	}
	if j.Location != "Bangalore, Karnataka" || !slices.Equal(j.FallbackCountries, []string{"in"}) {
		t.Errorf("location %q, fallback %v", j.Location, j.FallbackCountries)
	}
	if j.ExperienceYearsMin == nil || *j.ExperienceYearsMin != 4 || j.EmploymentType != "full_time" {
		t.Errorf("experience %v, employment %q", j.ExperienceYearsMin, j.EmploymentType)
	}
	if j.PostedAt == nil || j.PostedAt.UTC().Format("2006-01-02") != "2026-09-02" {
		t.Errorf("posted %v", j.PostedAt)
	}
	if !strings.Contains(j.Description, "Java Developer") {
		t.Errorf("description = %.120q", j.Description)
	}
	if j.SalaryMin != nil {
		t.Errorf("a posting with no baseSalary got one: %v", *j.SalaryMin)
	}
}

// Past the longest validity a stored posting is almost surely over, so its page is read twice as
// often. The age itself closes nothing (freehire#5881): the validity is the site's to change.
func TestShineRereadsOverduePostingsTwiceAsOften(t *testing.T) {
	const id = 19825107 // listed as posted on 2026-10-15: at most valid through 2026-12-14
	halfway := func(after time.Time) time.Time { return shineTurn(t, id, after).Add(shineRotation / 2) }
	valid := halfway(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	overdue := halfway(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{"half a rotation later, still valid", valid, false},
		{"half a rotation later, overdue", overdue, true},
		{"overdue, out of turn", overdue.Add(shineRunEvery), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &shineFake{}
			s := newTestShine(f)
			s.now = func() time.Time { return tc.now }
			jobs, err := s.FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id == "19825107" })
			if err != nil {
				t.Fatal(err)
			}
			read := slices.ContainsFunc(f.pages, func(u string) bool { return strings.HasSuffix(u, "/19825107") })
			i := slices.IndexFunc(jobs, func(j Job) bool { return j.ExternalID == "19825107" })
			if i < 0 || !jobs[i].SeenRefresh {
				t.Fatalf("jobs = %+v, want the stored posting refreshed", jobs)
			}
			if closed := jobs[i].ApplicationDeadline != nil; read != tc.want || closed != tc.want {
				t.Errorf("page read %v, row closed %v, want both %v", read, closed, tc.want)
			}
		})
	}
}

// A posting may be over long before the longest validity, and only its page says so: a stored
// posting's page is read again once per rotation.
func TestShineRereadsStoredPostingsInTurn(t *testing.T) {
	const gone = "19825107"
	for _, id := range []string{shinePageID, gone} {
		t.Run(id, func(t *testing.T) {
			n, _ := strconv.ParseInt(id, 10, 64)
			turn := shineTurn(t, n, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC))
			f := &shineFake{}
			s := newTestShine(f)
			read := func(at time.Time) Job {
				t.Helper()
				f.pages = nil
				s.now = func() time.Time { return at }
				jobs, err := s.FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return true })
				if err != nil {
					t.Fatal(err)
				}
				i := slices.IndexFunc(jobs, func(j Job) bool { return j.ExternalID == id })
				if len(jobs) != 5 || i < 0 {
					t.Fatalf("jobs = %+v, want all five stored postings", jobs)
				}
				return jobs[i]
			}
			readPage := func() bool {
				return slices.ContainsFunc(f.pages, func(u string) bool { return strings.HasSuffix(u, "/"+id) })
			}

			j := read(turn)
			if !readPage() || j.ApplicationDeadline == nil {
				t.Fatalf("pages %v, job %+v, want the page read and a deadline", f.pages, j)
			}
			day := j.ApplicationDeadline.Format(time.DateOnly)
			switch id {
			case shinePageID:
				if j.SeenRefresh || day != "2026-11-01" || j.Description == "" {
					t.Errorf("job = %+v, want the page's posting with its validThrough", j)
				}
			case gone:
				if !j.SeenRefresh || day != turn.AddDate(0, 0, -1).Format(time.DateOnly) {
					t.Errorf("job = %+v, want a refresh that closes the row", j)
				}
			}

			if j := read(turn.Add(shineRunEvery)); readPage() || !j.SeenRefresh || j.ApplicationDeadline != nil {
				t.Errorf("next run: pages %v, job %+v, want a plain refresh", f.pages, j)
			}
		})
	}
}

// The seen-set leaves a closed row out for two weeks after its deadline, so a posting that is over
// looks new. Reading it on every run would leave no budget for the rotation.
func TestShineReadsOldUnstoredPostingsInTurn(t *testing.T) {
	const id = 19825107 // listed as posted on 2026-10-15
	turn := shineTurn(t, id, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		at   time.Time
		want bool
	}{{turn, true}, {turn.Add(shineRunEvery), false}} {
		f := &shineFake{}
		s := newTestShine(f)
		s.now = func() time.Time { return tc.at }
		if _, err := s.Fetch(context.Background(), CompanyEntry{}); err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(f.pages, func(u string) bool { return strings.HasSuffix(u, "/19825107") }); got != tc.want {
			t.Errorf("at %s read %v, want the old posting read: %v", tc.at, f.pages, tc.want)
		}
	}
}

// When every page answers 404 the site has changed. Closing rows on that would empty the source.
// One page that still answers says it has not.
func TestShineFailsWhenEveryPageIsGone(t *testing.T) {
	for _, tc := range []struct {
		gone    int
		live    bool
		wantErr bool
	}{
		{shineAllGone - 1, false, false},
		{shineAllGone, false, true},
		{shineAllGone, true, false},
	} {
		var b strings.Builder
		b.WriteString("<urlset>")
		entry := func(id string) {
			fmt.Fprintf(&b, "<url><loc>https://www.shine.com/jobs/a/b/%s</loc><lastmod>2026-10-24T10:00:00+05:30</lastmod></url>", id)
		}
		for i := range tc.gone {
			entry(strconv.Itoa(19900000 + i))
		}
		if tc.live {
			entry(shinePageID)
		}
		b.WriteString("</urlset>")
		_, err := newTestShine(&shineFake{sitemap: b.String()}).Fetch(context.Background(), CompanyEntry{})
		if (err != nil) != tc.wantErr {
			t.Errorf("%d gone pages, a live one %v: err = %v, want an error: %v", tc.gone, tc.live, err, tc.wantErr)
		}
	}
}

func TestShineGateJudgesThePostingByItsURL(t *testing.T) {
	f := &shineFake{}
	var asked []string
	gate := DetailGate{
		Covered: func(cs []string) map[string]bool {
			asked = cs
			return map[string]bool{"md shakeel ahamed": true, "eklavya placements": true}
		},
	}
	jobs, err := newTestShine(f).FetchNewGated(context.Background(), CompanyEntry{}, func(string) bool { return false }, gate)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(asked, "crossroad solution") {
		t.Errorf("gate was asked about %v, want the employers the URLs spell", asked)
	}
	for _, u := range f.pages {
		if strings.HasSuffix(u, "/19825107") || strings.HasSuffix(u, "/19825122") {
			t.Errorf("a condemned posting's page was read: %s", u)
		}
	}
	if len(f.pages) != 3 || len(jobs) != 3 {
		t.Errorf("read %d pages and yielded %d jobs, want 3 and 3 (2 condemned + 1 read)", len(f.pages), len(jobs))
	}
}

func TestShineBoundDefersTheOldest(t *testing.T) {
	f := &shineFake{}
	s := newTestShine(f)
	s.maxNewPerRun = 1
	if _, err := s.Fetch(context.Background(), CompanyEntry{}); err != nil {
		t.Fatal(err)
	}
	if len(f.pages) != 1 || !strings.HasSuffix(f.pages[0], "/19825133") {
		t.Errorf("pages = %v, want only the newest id", f.pages)
	}
}

func TestShineFailsWhenNoPageAnswers(t *testing.T) {
	f := &shineFake{pageErr: errors.New("connection reset")}
	if _, err := newTestShine(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a crawl whose every page failed reported success")
	}
}

func TestShineParsePosting(t *testing.T) {
	p, ok := shineParsePosting("https://www.shine.com/jobs/senior-data-engineer-1/mastercard/19679658")
	if !ok || p.id != 19679658 || p.title != "senior data engineer 1" || p.company != "mastercard" {
		t.Errorf("parsed %+v, %v", p, ok)
	}
	for _, bad := range []string{"https://www.shine.com/jobs/x/19679658", "https://www.shine.com/job-search/x/y/1", "https://www.shine.com/jobs/x/y/z"} {
		if _, ok := shineParsePosting(bad); ok {
			t.Errorf("%s parsed as a posting", bad)
		}
	}
}

func TestShineJobMapsSalaryAndAllIndia(t *testing.T) {
	var ld shineLD
	ld.Title, ld.Description = "Financial Analyst", "<p>Analyse.</p>"
	ld.HiringOrganization.Name = "Acme"
	ld.BaseSalary.Currency = "INR"
	ld.BaseSalary.Value.UnitText, ld.BaseSalary.Value.MinValue, ld.BaseSalary.Value.MaxValue = "YEAR", 1200000, 1600000
	ld.JobLocation = append(ld.JobLocation, struct {
		Address struct {
			Locality string `json:"addressLocality"`
			Region   string `json:"addressRegion"`
		} `json:"address"`
	}{})
	ld.JobLocation[0].Address.Locality = "All India"
	j, ok := shineJob(ld, shinePosting{id: 1, url: "https://www.shine.com/jobs/a/b/1"})
	if !ok {
		t.Fatal("rejected")
	}
	if j.SalaryMin == nil || *j.SalaryMin != 1200000 || *j.SalaryMax != 1600000 || j.SalaryCurrency != "INR" || j.SalaryPeriod != "year" {
		t.Errorf("salary %v-%v %s %s", j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
	}
	if j.Location != "India" {
		t.Errorf("location = %q", j.Location)
	}
}
