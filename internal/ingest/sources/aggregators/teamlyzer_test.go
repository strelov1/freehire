package aggregators

import (
	"context"
	"embed"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	xhtml "golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

//go:embed testdata/teamlyzer
var teamlyzerFixtures embed.FS

type teamlyzerFake struct {
	pages map[string]string
	errs  map[string]error

	mu      sync.Mutex
	fetched []string
}

func (f *teamlyzerFake) GetHTML(_ context.Context, u string) (*xhtml.Node, error) {
	f.mu.Lock()
	f.fetched = append(f.fetched, u)
	f.mu.Unlock()
	if err := f.errs[u]; err != nil {
		return nil, err
	}
	body, ok := f.pages[u]
	if !ok {
		return nil, &kit.StatusError{Method: "GET", Code: 404, URL: u}
	}
	return xhtml.Parse(strings.NewReader(body))
}

func teamlyzerFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := teamlyzerFixtures.ReadFile("testdata/teamlyzer/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newTeamlyzerFake(t *testing.T) *teamlyzerFake {
	t.Helper()
	return &teamlyzerFake{
		pages: map[string]string{
			"https://pt.teamlyzer.com/companies/jobs?page=1":                                        teamlyzerFixture(t, "list1.html"),
			"https://pt.teamlyzer.com/companies/jobs?page=2":                                        teamlyzerFixture(t, "list2.html"),
			"https://pt.teamlyzer.com/companies/jobs?page=3":                                        teamlyzerFixture(t, "list3.html"),
			"https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882": teamlyzerFixture(t, "job.html"),
		},
		errs: map[string]error{},
	}
}

func TestTeamlyzerListsAndStopsAtRepeatedPromotedPage(t *testing.T) {
	f := newTeamlyzerFake(t)
	postings, err := (teamlyzer{http: f}).list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range postings {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []string{"23882", "1297", "999"}) {
		t.Fatalf("ids = %v, want [23882 1297 999]", ids)
	}
	if len(f.fetched) != 3 {
		t.Fatalf("fetched %v, want pages 1..3 only", f.fetched)
	}
	if p := postings[0]; p.Title != "Senior Python Backend Engineer" || p.Company != "Intellias" || p.URL != "https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882" {
		t.Errorf("card = %+v", p)
	}
}

func TestTeamlyzerHydratesNewAndRefreshesSeen(t *testing.T) {
	f := newTeamlyzerFake(t)
	f.errs["https://pt.teamlyzer.com/companies/acme/job/gone-role-999"] = &kit.StatusError{Method: "GET", Code: 404}
	seen := func(id string) bool { return id == "1297" }
	var h kit.HydratingSource = teamlyzer{http: f}
	jobs, err := h.FetchNew(context.Background(), kit.CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]kit.Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %+v, want refresh + hydrated (404 gone)", jobs)
	}
	if r := byID["1297"]; !r.SeenRefresh || r.Title != "Java Developer - Lisboa" || r.Company != "Devoteam Portugal" {
		t.Errorf("seen = %+v", r)
	}
	j := byID["23882"]
	if j.SeenRefresh || j.Title != "Senior Python Backend Engineer" || j.Company != "Intellias" {
		t.Errorf("hydrated identity = %+v", j)
	}
	if j.URL != "https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882" {
		t.Errorf("URL = %q", j.URL)
	}
	if !j.Remote || j.WorkMode != "remote" {
		t.Errorf("remote = %v mode = %q", j.Remote, j.WorkMode)
	}
	if j.Location != "Portugal" || !slices.Equal(j.Countries, []string{"pt"}) {
		t.Errorf("location = %q countries = %v", j.Location, j.Countries)
	}
	if j.EmploymentType != "full_time" {
		t.Errorf("employment type = %q", j.EmploymentType)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-12-09" {
		t.Errorf("posted at = %v", j.PostedAt)
	}
	if j.ApplicationDeadline == nil || j.ApplicationDeadline.Format("2006-01-02") != "2027-01-08" {
		t.Errorf("deadline = %v", j.ApplicationDeadline)
	}
	if !slices.Contains(j.Skills, "python") || !slices.Contains(j.Skills, "docker") {
		t.Errorf("skills = %v, want python and docker", j.Skills)
	}
	if j.SalaryMin == nil || *j.SalaryMin != 52000 || j.SalaryMax == nil || *j.SalaryMax != 60000 || j.SalaryCurrency != "EUR" || j.SalaryPeriod != "year" {
		t.Errorf("salary = %v-%v %s/%s", j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
	}
	if !strings.Contains(j.Description, "Build secure APIs") {
		t.Errorf("description = %q", j.Description)
	}
	for _, u := range f.fetched {
		if strings.Contains(u, "java-developer-lisboa-1297") {
			t.Errorf("fetched detail of seen posting: %s", u)
		}
	}
}

func TestTeamlyzerFailsWhenNoDetailAnswers(t *testing.T) {
	f := newTeamlyzerFake(t)
	f.errs["https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882"] = errors.New("connection refused")
	f.errs["https://pt.teamlyzer.com/companies/acme/job/gone-role-999"] = errors.New("connection refused")
	if _, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(id string) bool { return id == "1297" }); err == nil {
		t.Fatal("want an error when no detail answers")
	}
}

func TestTeamlyzerFetchMapsCardsWithoutDetails(t *testing.T) {
	f := newTeamlyzerFake(t)
	jobs, err := (teamlyzer{http: f}).Fetch(context.Background(), kit.CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("len = %d, want 3", len(jobs))
	}
	if jobs[0].ExternalID != "23882" || jobs[0].Description != "" {
		t.Errorf("job = %+v", jobs[0])
	}
	for _, u := range f.fetched {
		if strings.Contains(u, "/job/") {
			t.Errorf("Fetch requested detail %s", u)
		}
	}
}

func TestTeamlyzerFailsOnEmptyListingPage(t *testing.T) {
	f := &teamlyzerFake{pages: map[string]string{"https://pt.teamlyzer.com/companies/jobs?page=1": "<html></html>"}, errs: map[string]error{}}
	if _, err := (teamlyzer{http: f}).list(context.Background()); err == nil {
		t.Fatal("want an error for a listing page with no postings")
	}
}

func TestTeamlyzerIsFullCatalogAndClosesDisappearedEmployer(t *testing.T) {
	card := func(company, id, title string) string {
		return `<div class="panel jobcard"><h4 class="jobcard__title"><a class="jobcard__title-link" href="/companies/` + company + `/job/` + title + `-` + id + `">` + title + `</a></h4><a class="jobcard__company" href="/companies/` + company + `">` + company + `</a></div>`
	}
	f := &teamlyzerFake{
		pages: map[string]string{
			// The stored catalogue still holds employer beta's last posting (id 2) and alpha's
			// posting (id 1), but this run's listing only names alpha; page 2 repeats alpha so
			// the walk ends.
			"https://pt.teamlyzer.com/companies/jobs?page=1": `<html>` + card("alpha", "1", "one") + `</html>`,
			"https://pt.teamlyzer.com/companies/jobs?page=2": `<html>` + card("alpha", "1", "one") + `</html>`,
		},
		errs: map[string]error{},
	}
	if _, ok := NewTeamlyzer(f).(interface{ FullCatalog() }); !ok {
		t.Fatal("teamlyzer must be a full catalogue: a finished listing is proof that an absent posting is gone")
	}
	seen := func(id string) bool { return id == "1" || id == "2" }
	jobs, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "1" || !jobs[0].SeenRefresh {
		t.Fatalf("jobs = %+v, want only employer alpha's seen refresh; employer beta's vanished posting is omitted for the source sweep", jobs)
	}
}

func TestTeamlyzerListingFailureFailsWholeWalk(t *testing.T) {
	f := newTeamlyzerFake(t)
	f.errs["https://pt.teamlyzer.com/companies/jobs?page=2"] = errors.New("connection refused")
	if _, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return true }); err == nil {
		t.Fatal("a failed listing page must fail the crawl, not return a truncated catalogue")
	}
}

func TestTeamlyzerKeepsDeferredIdentitiesPastBudget(t *testing.T) {
	old := teamlyzerHydration.MaxNewPerRun
	teamlyzerHydration.MaxNewPerRun = 1
	t.Cleanup(func() { teamlyzerHydration.MaxNewPerRun = old })

	f := newTeamlyzerFake(t)
	jobs, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("jobs = %+v, want the hydrated posting and two deferred identities", jobs)
	}
	deferred := map[string]bool{}
	for _, j := range jobs {
		if j.ExternalID == "23882" {
			if j.Unreadable || j.Description == "" {
				t.Errorf("hydrated posting = %+v", j)
			}
			continue
		}
		if !j.Unreadable || !j.Deferred || j.SeenRefresh || j.URL == "" {
			t.Errorf("posting past the budget = %+v, want a Deferred identity", j)
		}
		deferred[j.ExternalID] = true
	}
	if !deferred["1297"] || !deferred["999"] {
		t.Errorf("deferred ids = %v, want 1297 and 999", deferred)
	}
}
