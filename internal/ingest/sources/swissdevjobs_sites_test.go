package sources

import (
	"context"
	"embed"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

//go:embed testdata/germantechjobs testdata/devitjobscom
var siteFixtures embed.FS

// The DevITjobs sites share swissdevjobs.go; their fixtures are trimmed from the live feeds and
// posting pages read from the crawl host on 2026-12-17.

// siteFake serves one site's feed and pages from fixtures; an unknown URL answers 404.
type siteFake struct {
	t     *testing.T
	site  swissdevjobsSite
	dir   string
	pages map[string]string
	gets  []string
}

func newSiteFake(t *testing.T, site swissdevjobsSite, dir string) *siteFake {
	t.Helper()
	b, err := siteFixtures.ReadFile("testdata/" + dir + "/posting.html")
	if err != nil {
		t.Fatal(err)
	}
	f := &siteFake{t: t, site: site, dir: dir, pages: map[string]string{}}
	rows := f.rows()
	f.pages[site.base+"/jobs/"+rows[0].Slug] = string(b)
	return f
}

func (f *siteFake) rows() []swissdevjobsJob {
	b, err := siteFixtures.ReadFile("testdata/" + f.dir + "/jobsLight.json")
	if err != nil {
		f.t.Fatal(err)
	}
	var rows []swissdevjobsJob
	if err := json.Unmarshal(b, &rows); err != nil {
		f.t.Fatal(err)
	}
	return rows
}

func (f *siteFake) GetJSON(_ context.Context, u string, v any) error {
	f.gets = append(f.gets, u)
	if u != f.site.base+"/api/jobsLight" {
		return &StatusError{Code: 404}
	}
	b, err := siteFixtures.ReadFile("testdata/" + f.dir + "/jobsLight.json")
	if err != nil {
		f.t.Fatal(err)
	}
	return json.Unmarshal(b, v)
}

func (f *siteFake) GetText(_ context.Context, u string) (string, error) {
	f.gets = append(f.gets, u)
	body, ok := f.pages[u]
	if !ok {
		return "", &StatusError{Code: 404}
	}
	return body, nil
}

func (f *siteFake) adapter() swissdevjobs {
	return swissdevjobs{site: f.site, get: f, limiter: noWait{}, maxNewPerRun: swissdevjobsMaxNewPerRun, deadlineMargin: swissdevjobsDeadlineMargin}
}

func TestDevITJobsSiteIdentity(t *testing.T) {
	for key, mk := range map[string]func(swissdevjobsHTTP) Source{
		"swissdevjobs":   NewSwissDevJobs,
		"germantechjobs": NewGermanTechJobs,
		"devitjobsuk":    NewDevITJobsUK,
		"devitjobsnl":    NewDevITJobsNL,
		"devitjobscom":   NewDevITJobsCom,
	} {
		s := mk(nil)
		if s.Provider() != key {
			t.Errorf("%s: provider = %q", key, s.Provider())
		}
		if _, ok := s.(interface{ Boardless() }); !ok {
			t.Errorf("%s: not boardless", key)
		}
	}
}

func TestGermanTechJobsReadsEURFromItsOwnHost(t *testing.T) {
	f := newSiteFake(t, germanTechJobsSite, "germantechjobs")
	jobs, err := f.adapter().FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d; want 1", len(jobs))
	}
	j := jobs[0]
	if !strings.HasPrefix(j.URL, "https://germantechjobs.de/jobs/") || j.Company != "Vertec AG" || j.Description == "" {
		t.Errorf("job = %q / %q / desc %d", j.URL, j.Company, len(j.Description))
	}
	if j.SalaryCurrency != "EUR" || j.SalaryMin == nil || *j.SalaryMin != 60000 || j.SalaryPeriod != "year" {
		t.Errorf("salary = %v %s %s", j.SalaryMin, j.SalaryCurrency, j.SalaryPeriod)
	}
	if strings.Join(j.FallbackCountries, ",") != "de" {
		t.Errorf("fallback countries = %v", j.FallbackCountries)
	}
	for _, u := range f.gets {
		if !strings.HasPrefix(u, "https://germantechjobs.de/") {
			t.Errorf("requested %s", u)
		}
	}
}

func TestDevITJobsComSplitsCanadaFromTheStates(t *testing.T) {
	f := newSiteFake(t, devitjobsComSite, "devitjobscom")
	a := f.adapter()
	row := f.rows()[0]
	if row.State != "Canada" {
		t.Fatalf("fixture state = %q", row.State)
	}
	j := a.baseJob(row)
	if j.SalaryCurrency != "CAD" || strings.Join(j.FallbackCountries, ",") != "ca" {
		t.Errorf("canada = %s %v", j.SalaryCurrency, j.FallbackCountries)
	}
	row.State = "Texas"
	j = a.baseJob(row)
	if j.SalaryCurrency != "USD" || strings.Join(j.FallbackCountries, ",") != "us" {
		t.Errorf("texas = %s %v", j.SalaryCurrency, j.FallbackCountries)
	}
	jobs, err := a.FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil || len(jobs) != 1 || jobs[0].Description == "" {
		t.Fatalf("jobs = %+v, err %v", jobs, err)
	}
}

func TestDevITJobsSitesCurrencyAndCountry(t *testing.T) {
	row := swissdevjobsJob{ID: "1", Slug: "x", Name: "x", Company: "x", SalaryFrom: new(float64)}
	*row.SalaryFrom = 50000
	for _, c := range []struct {
		site              swissdevjobsSite
		country, currency string
	}{
		{swissdevjobsSwissSite, "ch", "CHF"},
		{germanTechJobsSite, "de", "EUR"},
		{devitjobsUKSite, "gb", "GBP"},
		{devitjobsNLSite, "nl", "EUR"},
	} {
		j := swissdevjobs{site: c.site}.baseJob(row)
		if j.SalaryCurrency != c.currency || strings.Join(j.FallbackCountries, ",") != c.country {
			t.Errorf("%s: %s %v", c.site.provider, j.SalaryCurrency, j.FallbackCountries)
		}
		if j.URL != c.site.base+"/jobs/x" {
			t.Errorf("%s: url %q", c.site.provider, j.URL)
		}
	}
}

func TestDevITJobsPlaceholderIsRetriedUnderTheEnglishAddress(t *testing.T) {
	f := newSiteFake(t, devitjobsNLSite, "germantechjobs") // any posting page will do
	row := f.rows()[0]
	canonical := f.site.base + "/jobs/" + row.Slug
	f.pages[f.site.base+"/en/jobs/"+row.Slug] = f.pages[canonical]
	f.pages[canonical] = `<script>window.__detailedJob = "JOB_PLACEHOLDER"</script>`
	if _, ok, err := f.adapter().detail(context.Background(), row); err != nil || !ok {
		t.Fatalf("detail: ok=%v err=%v", ok, err)
	}
	// The Swiss locale variants are not tried on a site that has none.
	for _, u := range f.gets {
		if strings.Contains(u, "/de/jobs/") || strings.Contains(u, "/fr/jobs/") {
			t.Errorf("requested %s", u)
		}
	}
}
