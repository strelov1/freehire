package aggregators

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	xhtml "golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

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

const teamlyzerList1 = `<html><body>
<div class="row jobboard-ad jobboard-ad--promoted"><div class="panel jobcard">
<h4 class="jobcard__title"><a class="jobcard__title-link" href="/companies/intellias/job/senior-python-backend-engineer-23882">Senior Python Backend Engineer</a></h4>
<a class="jobcard__company" href="/companies/intellias">Intellias</a>
<span class="jobcard__location">Lisboa (Regime: Híbrido)</span>
</div></div>
<div class="row"><div class="panel jobcard">
<h4 class="jobcard__title"><a class="jobcard__title-link" href="/companies/devoteam-portugal/job/java-developer-lisboa-1297">Java Developer - Lisboa</a></h4>
<a class="jobcard__company" href="/companies/devoteam-portugal">Devoteam Portugal</a>
<span class="jobcard__location">Lisboa</span>
</div></div>
</body></html>`

const teamlyzerList2 = `<html><body>
<div class="panel jobcard">
<h4 class="jobcard__title"><a class="jobcard__title-link" href="/companies/intellias/job/senior-python-backend-engineer-23882">Senior Python Backend Engineer</a></h4>
<a class="jobcard__company" href="/companies/intellias">Intellias</a></div>
<div class="panel jobcard">
<h4 class="jobcard__title"><a class="jobcard__title-link" href="/companies/acme/job/gone-role-999">Gone Role</a></h4>
<a class="jobcard__company" href="/companies/acme">Acme</a></div>
</body></html>`

const teamlyzerList3 = `<html><body>
<div class="panel jobcard">
<h4 class="jobcard__title"><a class="jobcard__title-link" href="/companies/intellias/job/senior-python-backend-engineer-23882">Senior Python Backend Engineer</a></h4>
<a class="jobcard__company" href="/companies/intellias">Intellias</a></div>
</body></html>`

const teamlyzerJobHTML = `<html><head><script type="application/ld+json">
{
  "@context": "https://schema.org",
  "@type": "JobPosting",
  "title": "Senior Python Backend Engineer",
  "description": "We are looking for a Senior Python Backend Engineer. Build secure APIs.",
  "identifier": {"@type": "PropertyValue", "name": "Intellias", "value": "dd10dc22-e07b-4e87-8b0f-921288f12065"},
  "datePosted": "2026-12-09",
  "validThrough": "2027-01-08",
  "employmentType": "FULL_TIME",
  "skills": ["python", "docker", "fast-api"],
  "baseSalary": {"@type": "MonetaryAmount", "currency": "EUR", "value": {"@type": "QuantitativeValue", "minValue": 52000, "maxValue": 60000, "unitText": "YEAR"}},
  "hiringOrganization": {"@type": "Organization", "name": "Intellias"},
  "jobLocation": {"@type": "Place", "address": {"@type": "PostalAddress", "addressCountry": "PT"}},
  "jobLocationType": "TELECOMMUTE",
  "applicantLocationRequirements": {"@type": "Country", "name": "Portugal"},
  "url": "https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882"
}
</script></head></html>`

func newTeamlyzerFake() *teamlyzerFake {
	return &teamlyzerFake{
		pages: map[string]string{
			"https://pt.teamlyzer.com/companies/jobs?page=1":                                        teamlyzerList1,
			"https://pt.teamlyzer.com/companies/jobs?page=2":                                        teamlyzerList2,
			"https://pt.teamlyzer.com/companies/jobs?page=3":                                        teamlyzerList3,
			"https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882": teamlyzerJobHTML,
		},
		errs: map[string]error{},
	}
}

func TestTeamlyzerListsAndStopsAtRepeatedPromotedPage(t *testing.T) {
	f := newTeamlyzerFake()
	postings, err := teamlyzer{http: f}.list(context.Background())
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
	f := newTeamlyzerFake()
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
	f := newTeamlyzerFake()
	f.errs["https://pt.teamlyzer.com/companies/intellias/job/senior-python-backend-engineer-23882"] = errors.New("connection refused")
	f.errs["https://pt.teamlyzer.com/companies/acme/job/gone-role-999"] = errors.New("connection refused")
	if _, err := (teamlyzer{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(id string) bool { return id == "1297" }); err == nil {
		t.Fatal("want an error when no detail answers")
	}
}

func TestTeamlyzerFetchMapsCardsWithoutDetails(t *testing.T) {
	f := newTeamlyzerFake()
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
