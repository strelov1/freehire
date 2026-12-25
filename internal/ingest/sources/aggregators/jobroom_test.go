package aggregators

import (
	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// jobroomCatalogue is a test JSONPoster that behaves like the live search: it keeps the postings
// whose publication day is at most onlineSince days before its today, sorts them by that day
// ascending, serves the first page and refuses a page past the window or an onlineSince of 0.
type jobroomCatalogue struct {
	today time.Time
	// rollAfter, when set, moves today a day forward once that many requests were answered.
	rollAfter int
	ads       []jobroomAd
	failAt    map[int]bool
	requests  []jobroomQuery
	sorts     []string
}

func (f *jobroomCatalogue) PostJSON(_ context.Context, raw string, body, v any) error {
	q := body.(jobroomQuery)
	f.requests = append(f.requests, q)
	if len(f.requests) > 200 {
		return errors.New("jobroomCatalogue: the walk is looping")
	}
	if f.rollAfter > 0 && len(f.requests) == f.rollAfter+1 {
		f.today = f.today.AddDate(0, 0, 1)
	}
	if f.failAt[len(f.requests)] {
		return errors.New("jobroomCatalogue: boom")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	f.sorts = append(f.sorts, u.Query().Get("sort"))
	page, _ := strconv.Atoi(u.Query().Get("page"))
	size, _ := strconv.Atoi(u.Query().Get("size"))
	if q.OnlineSince < 1 || q.OnlineSince > jobroomMaxDays || (page+1)*size > jobroomWindow {
		return fmt.Errorf("jobroomCatalogue: refused onlineSince=%d page=%d size=%d", q.OnlineSince, page, size)
	}
	from := f.today.AddDate(0, 0, -q.OnlineSince).Format(time.DateOnly)
	var matched []jobroomHit
	for _, a := range f.ads {
		if a.Publication.StartDate >= from {
			matched = append(matched, jobroomHit{JobAdvertisement: a})
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		return matched[i].JobAdvertisement.Publication.StartDate < matched[j].JobAdvertisement.Publication.StartDate
	})
	served := matched[min(page*size, len(matched)):min((page+1)*size, len(matched))]
	b, err := json.Marshal(served)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// jobroomFakeAd is a minimal posting published on day (days before the catalogue's today).
func jobroomFakeAd(today time.Time, id string, day int) jobroomAd {
	var a jobroomAd
	a.ID = id
	a.Publication.StartDate = today.AddDate(0, 0, -day).Format(time.DateOnly)
	a.JobContent.JobDescriptions = []jobroomDescription{{"de", "Stelle " + id, "Text"}}
	a.JobContent.Company = &jobroomCompany{Name: "Firma " + id}
	return a
}

var jobroomToday = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

// jobroomDays builds a catalogue with perDay[i] postings published i days before today.
func jobroomDays(perDay map[int]int) []jobroomAd {
	var ads []jobroomAd
	for day, n := range perDay {
		for i := range n {
			ads = append(ads, jobroomFakeAd(jobroomToday, fmt.Sprintf("d%d-%d", day, i), day))
		}
	}
	return ads
}

func jobroomIDs(jobs []kit.Job) []string {
	var ids []string
	for _, j := range jobs {
		ids = append(ids, j.ExternalID)
	}
	slices.Sort(ids)
	return ids
}

func TestJobroomWalksEveryDayPastTheWindow(t *testing.T) {
	// 60 days back (the oldest the API serves) to today, uneven days and some empty ones; a page
	// of 4 holds any one day, never the whole catalogue.
	perDay := map[int]int{60: 2, 59: 3, 41: 1, 40: 3, 12: 2, 3: 3, 1: 1, 0: 2}
	f := &jobroomCatalogue{today: jobroomToday, ads: jobroomDays(perDay)}
	jobs, err := jobroom{http: f, pageSize: 4}.Fetch(context.Background(), kit.CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	var want []string
	for _, a := range f.ads {
		want = append(want, a.ID)
	}
	slices.Sort(want)
	if got := jobroomIDs(jobs); !slices.Equal(got, want) {
		t.Errorf("listed %v, want every posting %v", got, want)
	}
	if f.requests[0].OnlineSince != jobroomMaxDays || f.requests[0].DisplayRestricted {
		t.Errorf("first request %+v, want onlineSince=%d and public postings only", f.requests[0], jobroomMaxDays)
	}
	for i, s := range f.sorts {
		if s != "date_asc" {
			t.Errorf("request %d sorted %q, want date_asc", i, s)
		}
	}
}

func TestJobroomResumesAfterAnEmptyOldestDay(t *testing.T) {
	// Nothing was published 60 days ago, so the first page's oldest day overstates the portal's
	// today; the walk must still reach every day, rereading rather than skipping.
	f := &jobroomCatalogue{today: jobroomToday, ads: jobroomDays(map[int]int{58: 3, 57: 3, 2: 2})}
	jobs, err := jobroom{http: f, pageSize: 4}.Fetch(context.Background(), kit.CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 8 {
		t.Errorf("listed %v, want all 8 postings", jobroomIDs(jobs))
	}
}

func TestJobroomSurvivesThePortalsMidnight(t *testing.T) {
	// The first page withholds the day 58 days back; the portal's day then rolls over, so the
	// onlineSince that reached it now starts a day later. The walk must still read it.
	f := &jobroomCatalogue{today: jobroomToday, rollAfter: 1, ads: jobroomDays(map[int]int{60: 2, 59: 1, 58: 3, 2: 1})}
	jobs, err := jobroom{http: f, pageSize: 4}.Fetch(context.Background(), kit.CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 7 {
		t.Errorf("listed %v, want all 7 postings", jobroomIDs(jobs))
	}
}

func TestJobroomEndsOnToday(t *testing.T) {
	// A page ending on today: the next window cannot start later than yesterday.
	t.Run("the rest fits a page", func(t *testing.T) {
		f := &jobroomCatalogue{today: jobroomToday, ads: jobroomDays(map[int]int{20: 2, 1: 1, 0: 2})}
		jobs, err := jobroom{http: f, pageSize: 4}.Fetch(context.Background(), kit.CompanyEntry{})
		if err != nil || len(jobs) != 5 {
			t.Errorf("Fetch = %v, %v; want all 5 postings", jobroomIDs(jobs), err)
		}
	})
	t.Run("yesterday and today outgrow a page", func(t *testing.T) {
		f := &jobroomCatalogue{today: jobroomToday, ads: jobroomDays(map[int]int{20: 2, 1: 3, 0: 2})}
		if _, err := (jobroom{http: f, pageSize: 4}).Fetch(context.Background(), kit.CompanyEntry{}); err == nil || strings.Contains(err.Error(), "looping") {
			t.Errorf("Fetch error = %v, want the walk to stop as unproven", err)
		}
	})
}

func TestJobroomFailsAnUnprovenRead(t *testing.T) {
	cases := map[string]*jobroomCatalogue{
		// One day holds more postings than a page: its tail cannot be read.
		"a day outgrows the page": {today: jobroomToday, ads: jobroomDays(map[int]int{30: 5, 2: 1})},
		"empty catalogue":         {today: jobroomToday},
		"first request fails":     {today: jobroomToday, ads: jobroomDays(map[int]int{30: 3, 2: 3}), failAt: map[int]bool{1: true}},
		"a later request fails":   {today: jobroomToday, ads: jobroomDays(map[int]int{30: 3, 2: 3}), failAt: map[int]bool{2: true}},
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			if jobs, err := (jobroom{http: f, pageSize: 4}).Fetch(context.Background(), kit.CompanyEntry{}); err == nil {
				t.Errorf("Fetch succeeded with %d postings, want an error", len(jobs))
			}
		})
	}
}

func TestJobroomMapsALivePage(t *testing.T) {
	raw, err := os.ReadFile("testdata/jobroom/search.json")
	if err != nil {
		t.Fatal(err)
	}
	var hits []jobroomHit
	if err := json.Unmarshal(raw, &hits); err != nil {
		t.Fatal(err)
	}
	var jobs []kit.Job
	for _, h := range hits {
		if j, ok := h.JobAdvertisement.toJob(); ok {
			jobs = append(jobs, j)
		}
	}
	// The third posting is anonymous: it names the employment service's desk, not an employer.
	if len(jobs) != 2 {
		t.Fatalf("mapped %d postings, want 2 (the anonymous one dropped)", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "556d8341-aed8-470b-a5e7-070410008887" ||
		j.URL != "https://www.job-room.ch/job-search/556d8341-aed8-470b-a5e7-070410008887" ||
		j.Title != "Ressortleiter/-in Kundenmanagement" || j.Company != "Amt für Informatik" ||
		j.Location != "Frauenfeld, TG, CH" || !slices.Equal(j.Countries, []string{"ch"}) ||
		j.EmploymentType != "full_time" || j.PostedAt == nil || j.PostedAt.Format(time.DateOnly) != "2026-12-07" {
		t.Errorf("mapped %+v", j)
	}
	if j.ApplyMethod != kit.ApplyExternal || !strings.Contains(j.ExternalApplyURL, "/redirect/") {
		t.Errorf("apply = %q %q, want the posting's apply form", j.ApplyMethod, j.ExternalApplyURL)
	}
	if !strings.Contains(j.Description, "<strong>") || !strings.Contains(j.Description, "<li>") || strings.Contains(j.Description, "**") {
		t.Errorf("description not rendered from Markdown: %q", j.Description)
	}
	if fr := jobs[1]; fr.Title != "Constructeur métallique / Constructrice métallique" || fr.ApplyMethod != kit.ApplyExternal {
		t.Errorf("mapped %+v", fr)
	}
}

func TestJobroomPrefersTheEnglishDescription(t *testing.T) {
	a := jobroomFakeAd(jobroomToday, "x", 0)
	a.JobContent.JobDescriptions = append(a.JobContent.JobDescriptions, jobroomDescription{"en", "Engineer", "English text"})
	j, ok := a.toJob()
	if !ok || j.Title != "Engineer" {
		t.Errorf("toJob = %+v, %v; want the English title", j, ok)
	}
}

func TestJobroomEmploymentType(t *testing.T) {
	for _, c := range []struct{ lo, hi, want string }{
		{"100", "100", "full_time"},
		{"40", "60", "part_time"},
		{"80", "100", ""},
		{"", "", ""},
	} {
		a := jobroomFakeAd(jobroomToday, "x", 0)
		a.JobContent.Employment = &jobroomEmployment{c.lo, c.hi}
		if got := a.employmentType(); got != c.want {
			t.Errorf("workload %s-%s: %q, want %q", c.lo, c.hi, got, c.want)
		}
	}
}

func TestJobroomProvider(t *testing.T) {
	if got := NewJobroom(nil).Provider(); got != "jobroom" {
		t.Errorf("Provider() = %q", got)
	}
}
