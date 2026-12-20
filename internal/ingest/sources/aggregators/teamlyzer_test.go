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
	"github.com/strelov1/freehire/internal/platform/json"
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

const teamlyzerJobURL = "https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882"

func newTeamlyzerFake(t *testing.T) *teamlyzerFake {
	t.Helper()
	return &teamlyzerFake{
		pages: map[string]string{
			"https://pt.teamlyzer.com/companies/jobs?page=1": teamlyzerFixture(t, "list1.html"),
			"https://pt.teamlyzer.com/companies/jobs?page=2": teamlyzerFixture(t, "list2.html"),
			"https://pt.teamlyzer.com/companies/jobs?page=3": teamlyzerFixture(t, "list3.html"),
			teamlyzerJobURL: teamlyzerFixture(t, "job.html"),
		},
		errs: map[string]error{},
	}
}

func jobsByID(jobs []kit.Job) map[string]kit.Job {
	out := map[string]kit.Job{}
	for _, j := range jobs {
		out[j.ExternalID] = j
	}
	return out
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
	if !slices.Equal(ids, []string{"23882", "1297", "999"}) || len(f.fetched) != 3 {
		t.Fatalf("ids=%v fetched=%v, want 23882,1297,999 from pages 1..3", ids, f.fetched)
	}
	if p := postings[0]; p.Title != "Senior Python Backend Engineer" || p.Company != "Intellias" || p.URL != teamlyzerJobURL {
		t.Errorf("card = %+v", p)
	}
}

func TestLDLocationRemoteUsesApplicantCountries(t *testing.T) {
	var p ldPosting
	raw := `{"jobLocation":{"address":{"addressCountry":"PT"}},"applicantLocationRequirements":{"name":"Spain"}}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if loc, countries := ldLocation(p.JobLocation, p.ApplicantLocationRequirements, true); loc != "Spain" || !slices.Equal(countries, []string{"es"}) {
		t.Errorf("remote location=%q countries=%v, want Spain and only es", loc, countries)
	}
	if _, countries := ldLocation(p.JobLocation, p.ApplicantLocationRequirements, false); !slices.Equal(countries, []string{"pt"}) {
		t.Errorf("nonremote countries=%v, want pt", countries)
	}
}

func TestTeamlyzerHydratesNewAndRefreshesSeen(t *testing.T) {
	f := newTeamlyzerFake(t)
	f.errs["https://pt.teamlyzer.com/companies/acme/job/gone-role-999"] = &kit.StatusError{Method: "GET", Code: 404}
	jobs, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(id string) bool { return id == "1297" })
	if err != nil {
		t.Fatal(err)
	}
	byID := jobsByID(jobs)
	if len(jobs) != 2 {
		t.Fatalf("jobs = %+v, want refresh + hydrated (404 gone)", jobs)
	}
	if r := byID["1297"]; !r.SeenRefresh || r.Title != "Java Developer - Lisboa" || r.Company != "Devoteam Portugal" {
		t.Errorf("seen = %+v", r)
	}
	j := byID["23882"]
	if j.SeenRefresh || j.Title != "Senior Python Backend Engineer" || j.Company != "Intellias" || j.URL != teamlyzerJobURL ||
		!j.Remote || j.WorkMode != "remote" || j.EmploymentType != "full_time" {
		t.Errorf("hydrated job = %+v", j)
	}
	if j.Location != "Portugal" || !slices.Equal(j.Countries, []string{"pt"}) {
		t.Errorf("location=%q countries=%v", j.Location, j.Countries)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-12-09" || j.ApplicationDeadline == nil || j.ApplicationDeadline.Format("2006-01-02") != "2027-01-08" {
		t.Errorf("posted=%v deadline=%v", j.PostedAt, j.ApplicationDeadline)
	}
	if !slices.Contains(j.Skills, "python") || !slices.Contains(j.Skills, "docker") || !strings.Contains(j.Description, "Build secure APIs") {
		t.Errorf("skills=%v description=%q", j.Skills, j.Description)
	}
	if j.SalaryMin == nil || *j.SalaryMin != 52000 || j.SalaryMax == nil || *j.SalaryMax != 60000 || j.SalaryCurrency != "EUR" || j.SalaryPeriod != "year" {
		t.Errorf("salary = %v-%v %s/%s", j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
	}
	if slices.Contains(f.fetched, "https://pt.teamlyzer.com/companies/devoteam-portugal/job/java-developer-lisboa-1297") {
		t.Error("fetched detail of seen posting")
	}
}

func TestTeamlyzerFailures(t *testing.T) {
	cases := map[string]func(*teamlyzerFake){
		"empty first page": func(f *teamlyzerFake) { f.pages["https://pt.teamlyzer.com/companies/jobs?page=1"] = "<html></html>" },
		"listing page fails": func(f *teamlyzerFake) {
			f.errs["https://pt.teamlyzer.com/companies/jobs?page=2"] = errors.New("refused")
		},
		"no detail answers": func(f *teamlyzerFake) {
			f.errs[teamlyzerJobURL] = errors.New("refused")
			f.errs["https://pt.teamlyzer.com/companies/acme/job/gone-role-999"] = errors.New("refused")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := newTeamlyzerFake(t)
			setup(f)
			if _, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(id string) bool { return id == "1297" }); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestTeamlyzerIsFullCatalogAndClosesDisappearedEmployer(t *testing.T) {
	card := `<div class="panel jobcard"><h4 class="jobcard__title"><a class="jobcard__title-link" href="/companies/alpha/job/one-1">one</a></h4><a class="jobcard__company" href="/companies/alpha">alpha</a></div>`
	f := &teamlyzerFake{
		pages: map[string]string{
			"https://pt.teamlyzer.com/companies/jobs?page=1": `<html>` + card + `</html>`,
			"https://pt.teamlyzer.com/companies/jobs?page=2": `<html>` + card + `</html>`,
		},
		errs: map[string]error{},
	}
	if _, ok := NewTeamlyzer(f).(interface{ FullCatalog() }); !ok {
		t.Fatal("teamlyzer must be a full catalogue: a finished listing proves an absent posting is gone")
	}
	seen := func(id string) bool { return id == "1" || id == "2" }
	jobs, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, seen)
	if err != nil || len(jobs) != 1 || jobs[0].ExternalID != "1" || !jobs[0].SeenRefresh {
		t.Fatalf("jobs=%+v err=%v, want only alpha's seen refresh; vanished beta posting omitted", jobs, err)
	}
}

func TestTeamlyzerKeepsDeferredIdentitiesPastBudget(t *testing.T) {
	old := teamlyzerHydration.MaxNewPerRun
	teamlyzerHydration.MaxNewPerRun = 1
	t.Cleanup(func() { teamlyzerHydration.MaxNewPerRun = old })

	f := newTeamlyzerFake(t)
	jobs, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil || len(jobs) != 3 {
		t.Fatalf("jobs=%+v err=%v, want hydrated posting and two deferred identities", jobs, err)
	}
	byID := jobsByID(jobs)
	if j := byID["23882"]; j.Unreadable || j.Description == "" {
		t.Errorf("hydrated posting = %+v", j)
	}
	for _, id := range []string{"1297", "999"} {
		if d := byID[id]; !d.Deferred || !d.Unreadable || d.SeenRefresh || d.URL == "" {
			t.Errorf("posting %s past the budget = %+v, want a Deferred identity", id, d)
		}
	}
}
