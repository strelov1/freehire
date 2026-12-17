package sources

import (
	"context"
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

// The fixtures under testdata/jobsge are trimmed from live jobs.ge pages fetched 2026-12-17: the
// listing cut to two VIP and four standard rows (one with a city, one with a plain-text employer),
// and posting pages cut to the details table. 774997 is an ad written in Georgian (its English page
// is the template), 774983 one written in English (its Georgian page is the template).

type jobsgeFake struct {
	mu     sync.Mutex
	pages  map[string]string // url -> fixture file; an absent url answers 404
	inline map[string]string // url -> markup, taking precedence over pages
	fail   map[string]error
	hits   []string
	list   func(page int) string // listing page body
}

func (f *jobsgeFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.hits = append(f.hits, u)
	f.mu.Unlock()
	if err := f.fail[u]; err != nil {
		return nil, err
	}
	var body string
	if strings.HasPrefix(u, jobsgeBase+"/en/?page=") {
		var page int
		page, _ = strconv.Atoi(strings.TrimPrefix(u, jobsgeBase+"/en/?page="))
		body = f.list(page)
	} else {
		if markup, ok := f.inline[u]; ok {
			return html.Parse(strings.NewReader(markup))
		}
		file, ok := f.pages[u]
		if !ok {
			return nil, &StatusError{Method: "GET", Code: 404, URL: u}
		}
		b, err := os.ReadFile(fmt.Sprintf("testdata/jobsge/%s", file))
		if err != nil {
			return nil, err
		}
		body = string(b)
	}
	return html.Parse(strings.NewReader(body))
}

func jobsgeFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("testdata/jobsge/%s", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newJobsGeFake(t *testing.T) *jobsgeFake {
	t.Helper()
	listing := jobsgeFixture(t, "listing.html")
	return &jobsgeFake{
		list: func(int) string { return listing }, // every page repeats: the end after page 1
		pages: map[string]string{
			jobsgeBase + "/en/?view=jobs&id=774997": "en-stub-774997.html",
			jobsgeBase + "/ge/?view=jobs&id=774997": "ge-full-774997.html",
			jobsgeBase + "/en/?view=jobs&id=774983": "en-full-774983.html",
			jobsgeBase + "/ge/?view=jobs&id=774983": "ge-stub-774983.html",
			// 774995 (the ad listed with a city) reuses an English-written page: only its row matters.
			jobsgeBase + "/en/?view=jobs&id=774995": "en-full-774983.html",
		},
	}
}

func fastJobsGe(f *jobsgeFake) jobsge {
	s := NewJobsGe(f).(jobsge)
	s.limiter = noWait{}
	s.now = func() time.Time { return time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC) }
	return s
}

func TestJobsGeListingRows(t *testing.T) {
	f := newJobsGeFake(t)
	got, err := fastJobsGe(f).list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 {
		t.Fatalf("got %d rows, want 6 (2 VIP + 4 standard)", len(got))
	}
	byID := map[string]jobsgePosting{}
	for _, p := range got {
		byID[p.id] = p
	}
	p := byID["774997"]
	if p.title != "Cashier" || p.company != "Casino Jewel" {
		t.Errorf("774997 = %q / %q", p.title, p.company)
	}
	if p.published == nil || p.published.Format("2006-01-02") != "2026-12-17" ||
		p.deadline == nil || p.deadline.Format("2006-01-02") != "2027-01-17" {
		t.Errorf("774997 dates = %v .. %v", p.published, p.deadline)
	}
	if byID["774995"].city != "Poti" {
		t.Errorf("774995 city = %q", byID["774995"].city)
	}
	if byID["774980"].company != "Restaurant" {
		t.Errorf("a plain-text employer was lost: %q", byID["774980"].company)
	}
}

func TestJobsGeListRefusesAPageWithOnlyVIPRows(t *testing.T) {
	f := newJobsGeFake(t)
	full := jobsgeFixture(t, "listing.html")
	vipOnly := strings.Replace(full, `<table id="job_list_table">`, `<table class="vipEntries">`, 1)
	f.list = func(page int) string {
		if page == 1 {
			return full
		}
		return vipOnly
	}
	if _, err := fastJobsGe(f).list(context.Background()); err == nil {
		t.Error("a page that kept the VIP block but lost the numbered table ended the walk as a success")
	}
}

func TestJobsGeWalkEndsOnTheRepeatedLastPage(t *testing.T) {
	f := newJobsGeFake(t)
	// Page 1 holds the six ads, page 2 two more, every later page repeats page 2.
	one, two := jobsgeFixture(t, "listing.html"), strings.Replace(jobsgeFixture(t, "listing.html"), `id="774997"`, `id="700001"`, 1)
	two = strings.ReplaceAll(two, "view=jobs&id=774997", "view=jobs&id=700001")
	f.list = func(page int) string {
		if page == 1 {
			return one
		}
		return two
	}
	got, err := fastJobsGe(f).list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 7 {
		t.Errorf("got %d ads, want 7", len(got))
	}
	if len(f.hits) != 3 {
		t.Errorf("walked %d pages, want 3 (two new, then the repeat)", len(f.hits))
	}
}

func TestJobsGeListingFailures(t *testing.T) {
	f := newJobsGeFake(t)
	f.fail = map[string]error{jobsgeBase + "/en/?page=1": fmt.Errorf("reset")}
	if _, err := fastJobsGe(f).list(context.Background()); err == nil {
		t.Error("a failing first page did not fail the crawl")
	}
	f = newJobsGeFake(t)
	f.list = func(page int) string {
		if page == 1 {
			return jobsgeFixture(t, "listing.html")
		}
		return "<html><body></body></html>"
	}
	f.fail = map[string]error{jobsgeBase + "/en/?page=2": fmt.Errorf("reset")}
	if _, err := fastJobsGe(f).list(context.Background()); err == nil {
		t.Error("a failing later page did not fail the crawl (it would shrink the catalogue)")
	}
	// A 200 page with no row at all is not the end either: the site repeats a full page there.
	f.fail = nil
	if _, err := fastJobsGe(f).list(context.Background()); err == nil {
		t.Error("an unreadable later page ended the walk as a success")
	}
	f = newJobsGeFake(t)
	f.list = func(int) string { return "<html><body>moved</body></html>" }
	if _, err := fastJobsGe(f).list(context.Background()); err == nil {
		t.Error("a listing with no row succeeded")
	}
	// A listing that never repeats never proves its end.
	f = newJobsGeFake(t)
	n := 0
	f.list = func(page int) string {
		n++
		return strings.NewReplacer("774997", fmt.Sprint(800000+n), "774995", fmt.Sprint(900000+n)).Replace(jobsgeFixture(t, "listing.html"))
	}
	if _, err := fastJobsGe(f).list(context.Background()); err == nil {
		t.Error("an endless listing succeeded")
	}
}

func TestJobsGeBodyComesFromTheLanguageTheAdIsWrittenIn(t *testing.T) {
	f := newJobsGeFake(t)
	jobs, err := fastJobsGe(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	ge := byID["774997"]
	if !strings.Contains(ge.Description, "მოვალეობები") || strings.Contains(ge.Description, "See full text") {
		t.Errorf("Georgian ad body = %q", ge.Description)
	}
	en := byID["774983"]
	if !strings.Contains(en.Description, "Odoo Finance module") || strings.Contains(en.Description, "იხილეთ ამ განცხადების") {
		t.Errorf("English ad body = %q", en.Description)
	}
	if ge.URL != "https://jobs.ge/en/?view=jobs&id=774997" || len(ge.FallbackCountries) != 1 || ge.FallbackCountries[0] != "ge" {
		t.Errorf("identity/country = %q %v", ge.URL, ge.FallbackCountries)
	}
	if ge.Location != "" || byID["774995"].Location != "Poti, Georgia" {
		t.Errorf("locations = %q / %q", ge.Location, byID["774995"].Location)
	}
	if ge.IsTechHint || ge.ApplicationDeadline == nil {
		t.Errorf("hint/deadline = %v %v", ge.IsTechHint, ge.ApplicationDeadline)
	}
}

func TestJobsGeSeenAdsCostNoRequest(t *testing.T) {
	f := newJobsGeFake(t)
	jobs, err := fastJobsGe(f).FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id != "774983" })
	if err != nil {
		t.Fatal(err)
	}
	refreshed := 0
	for _, j := range jobs {
		if j.SeenRefresh {
			refreshed++
		}
	}
	if refreshed != 5 || len(jobs) != 6 {
		t.Errorf("refreshed %d of %d, want 5 of 6", refreshed, len(jobs))
	}
	for _, h := range f.hits {
		if strings.Contains(h, "id=774997") {
			t.Errorf("a stored ad was fetched: %s", h)
		}
	}
}

func TestJobsGeFailsWhenNoPostingPageAnswers(t *testing.T) {
	f := newJobsGeFake(t)
	f.fail = map[string]error{}
	for _, id := range []string{"774979", "774978", "774997", "774995", "774980", "774983"} {
		f.fail[jobsgeBase+"/en/?view=jobs&id="+id] = fmt.Errorf("reset")
	}
	if _, err := fastJobsGe(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a crawl that read none of the listed ads succeeded")
	}
}

func TestJobsGeDay(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	d := func(y int, m time.Month, day int) *time.Time {
		x := time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
		return &x
	}
	pub := jobsgeDay("17 December", now, false, nil)
	if !pub.Equal(*d(2026, 12, 17)) {
		t.Errorf("published = %v", pub)
	}
	if got := jobsgeDay("30 December", now, false, nil); !got.Equal(*d(2025, 12, 30)) {
		t.Errorf("a day later than tomorrow reads as last year, got %v", got)
	}
	if got := jobsgeDay("17 January", now, true, pub); !got.Equal(*d(2027, 1, 17)) {
		t.Errorf("deadline across the new year = %v", got)
	}
	if got := jobsgeDay("20 December", now, true, pub); !got.Equal(*d(2026, 12, 20)) {
		t.Errorf("deadline in the same year = %v", got)
	}
	// Tbilisi is already in the new year while UTC is still on 31 December.
	eve := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	if got := jobsgeDay("1 January", eve, false, nil); !got.Equal(*d(2027, 1, 1)) {
		t.Errorf("1 January seen from 31 December UTC = %v, want 2027-01-01", got)
	}
	for _, bad := range []string{"", "soon", "31 Smarch", "30 February"} {
		if jobsgeDay(bad, now, false, nil) != nil {
			t.Errorf("%q read as a date", bad)
		}
	}
}

func TestJobsGeIsAFullCatalogAggregator(t *testing.T) {
	if !slices.Contains(FullCatalogProviders(All(nil)), "jobsge") {
		t.Error("FullCatalogProviders(All(nil)) should include jobsge")
	}
}

func TestJobsGeAnAdWithNoTextKeepsTheTemplate(t *testing.T) {
	f := newJobsGeFake(t)
	f.inline = map[string]string{jobsgeBase + "/ge/?view=jobs&id=774997": `<html><body><table class="dtable"><tr><td class="dtitle"><b>x</b></td></tr><tr><td style="padding-top:30px"> <img src="a.jpg"/> </td></tr></table></body></html>`}
	jobs, err := fastJobsGe(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, j := range jobs {
		if j.ExternalID == "774997" {
			found = true
			if !strings.Contains(j.Description, "See full text") {
				t.Errorf("a picture-only ad lost its template body: %q", j.Description)
			}
		}
	}
	if !found {
		t.Error("a picture-only ad was dropped")
	}
}

func TestJobsGeBodyKeepsATableInsideTheDescription(t *testing.T) {
	f := newJobsGeFake(t)
	f.inline = map[string]string{jobsgeBase + "/en/?view=jobs&id=774983": `<html><body><table class="dtable"><tr><td class="dtitle"><b>x</b></td></tr><tr><td><p>Intro text</p><table><tr><td>Salary grid</td></tr></table><p>Closing words</p></td></tr></table></body></html>`}
	jobs, err := fastJobsGe(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.ExternalID == "774983" {
			if !strings.Contains(j.Description, "Intro text") || !strings.Contains(j.Description, "Closing words") {
				t.Errorf("a nested table cut the description: %q", j.Description)
			}
			return
		}
	}
	t.Error("posting 774983 missing")
}
