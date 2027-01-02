package sources

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const dynamiteBase = "https://dynamitejobs.com"

func dynamiteIndexXML() string {
	return `<?xml version="1.0"?><sitemapindex>` +
		`<sitemap><loc>` + dynamiteBase + `/sitemap/site.xml</loc></sitemap>` +
		`<sitemap><loc>` + dynamiteBase + `/sitemap/jobs-of-company.xml</loc></sitemap>` +
		`<sitemap><loc>` + dynamiteBase + `/sitemap/jobs-of-category.xml</loc></sitemap>` +
		`</sitemapindex>`
}

func dynamiteDetailHTML(title, company, countriesJSON, employmentType string) string {
	return `<html><head><script type="application/ld+json">` +
		`{"@context":"https://schema.org","@type":"BreadcrumbList","itemListElement":[]}` +
		`</script><script type="application/ld+json">` +
		`{"@context":"https://schema.org/","@type":"JobPosting",` +
		`"applicantLocationRequirements":` + countriesJSON + `,` +
		`"datePosted":"2026-11-16T00:28:21.240Z",` +
		`"description":"<h3>About</h3><p>Sell &amp; grow.</p>",` +
		`"employmentType":"` + employmentType + `",` +
		`"hiringOrganization":{"@type":"Organization","name":"` + company + `"},` +
		`"jobLocationType":"TELECOMMUTE","title":"` + title + `"}` +
		`</script></head><body></body></html>`
}

const (
	dynamiteJobA = dynamiteBase + "/company/acme/remote-job/account-executive"
	dynamiteJobB = dynamiteBase + "/company/globex/remote-job/support-lead"
)

func dynamiteFake() *routedHTTP {
	return (&routedHTTP{}).
		route("jobs-of-company.xml", urlsetXML(
			dynamiteJobA,
			dynamiteBase+"/skill/remote-b2b-sales-jobs",      // not a posting
			dynamiteBase+"/company/acme",                     // company page
			dynamiteBase+"/remote-jobs/business-development", // category page
		)).
		route("jobs-of-category.xml", urlsetXML(dynamiteJobA, dynamiteJobB)).
		route("site.xml", urlsetXML(dynamiteBase+"/enter/login")).
		route("/sitemap/index.xml", dynamiteIndexXML()).
		route("/company/acme/remote-job/account-executive", dynamiteDetailHTML(
			"Account Executive (SaaS / B2B), Remote Job", "Acme Inc",
			`[{"@type":"Country","name":"United States"}]`, "FULL_TIME")).
		route("/company/globex/remote-job/support-lead", dynamiteDetailHTML(
			"Support Lead, Remote Job", "Globex",
			`[{"@type":"Country","name":"Poland"},{"@type":"Country","name":"Portugal"},`+
				`{"@type":"Country","name":"Spain"},{"@type":"Country","name":"France"},`+
				`{"@type":"Country","name":"Germany"},{"@type":"Country","name":"Italy"}]`, "PART_TIME"))
}

func TestDynamiteJobsFetchMapsPostings(t *testing.T) {
	fake := dynamiteFake()
	jobs, err := NewDynamiteJobs(fake, fake).Fetch(context.Background(), CompanyEntry{Company: "Dynamite Jobs"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (non-posting pages excluded, repeats deduplicated)", len(jobs))
	}
	byID := jobsByID(jobs)
	a, ok := byID["acme/account-executive"]
	if !ok {
		t.Fatalf("missing acme/account-executive in %v", byID)
	}
	if a.Title != "Account Executive (SaaS / B2B)" {
		t.Errorf("Title = %q, want the ', Remote Job' suffix dropped", a.Title)
	}
	if a.Company != "Acme Inc" || a.URL != dynamiteJobA {
		t.Errorf("Company/URL = %q / %q", a.Company, a.URL)
	}
	if !a.Remote || a.WorkMode != "remote" {
		t.Errorf("Remote/WorkMode = %v / %q", a.Remote, a.WorkMode)
	}
	if a.EmploymentType != "full_time" {
		t.Errorf("EmploymentType = %q", a.EmploymentType)
	}
	if a.Location != "Remote - United States" {
		t.Errorf("Location = %q", a.Location)
	}
	if len(a.Countries) != 1 || a.Countries[0] != "us" {
		t.Errorf("Countries = %v, want [us]", a.Countries)
	}
	if a.PostedAt == nil || a.PostedAt.Format("2006-01-02") != "2026-11-16" {
		t.Errorf("PostedAt = %v", a.PostedAt)
	}
	if !strings.Contains(a.Description, "Sell &amp; grow") {
		t.Errorf("Description = %q", a.Description)
	}
	if a.IsTechHint {
		t.Error("IsTechHint set: the board is not technical-only")
	}

	b := byID["globex/support-lead"]
	if b.Location != "Remote" {
		t.Errorf("Location = %q, want bare Remote for a region-preset sized list", b.Location)
	}
	if len(b.Countries) != 6 {
		t.Errorf("Countries = %v, want all six", b.Countries)
	}
	if b.EmploymentType != "part_time" {
		t.Errorf("EmploymentType = %q", b.EmploymentType)
	}
}

func TestDynamiteJobsFetchNewSkipsSeenPostings(t *testing.T) {
	fake := dynamiteFake()
	seen := func(id string) bool { return id == "acme/account-executive" }
	jobs, err := NewDynamiteJobs(fake, fake).(HydratingSource).FetchNew(context.Background(), CompanyEntry{Company: "Dynamite Jobs"}, seen)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	var refreshed, hydrated int
	for _, j := range jobs {
		if j.SeenRefresh {
			refreshed++
		} else {
			hydrated++
		}
	}
	if refreshed != 1 || hydrated != 1 {
		t.Errorf("refreshed=%d hydrated=%d, want 1 and 1", refreshed, hydrated)
	}
}

func TestDynamiteJobsBudgetDefersTheRest(t *testing.T) {
	fake := dynamiteFake()
	s := dynamitejobs{sitemap: fake, pages: fake, maxNewPerRun: 1}
	jobs, err := s.Fetch(context.Background(), CompanyEntry{Company: "Dynamite Jobs"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 || jobs[0].Deferred || !jobs[1].Deferred {
		t.Errorf("got %+v, want one posting read under a budget of 1 and the other deferred", jobs)
	}
}

func TestDynamiteJobsSitemapFailureFailsTheCrawl(t *testing.T) {
	fake := (&routedHTTP{}).routeErr("sitemap/index.xml", errors.New("origin down"))
	if _, err := NewDynamiteJobs(fake, fake).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("want error on a broken sitemap index")
	}
}

// A block must not read as a quiet day, however few postings the run asked for.
func TestDynamiteJobsReadingNoneOfWhatItListedFails(t *testing.T) {
	for _, links := range [][]string{{dynamiteJobA}, {dynamiteJobA, dynamiteJobB}} {
		fake := (&routedHTTP{}).
			route("jobs-of-company.xml", urlsetXML(links...)).
			route("/sitemap/index.xml", `<sitemapindex><sitemap><loc>`+dynamiteBase+`/sitemap/jobs-of-company.xml</loc></sitemap></sitemapindex>`).
			routeErr("/company/", &StatusError{Code: 403})
		if _, err := NewDynamiteJobs(fake, fake).Fetch(context.Background(), CompanyEntry{}); err == nil {
			t.Errorf("every one of %d pages refused: want an error", len(links))
		}
	}
}

// One page that never reads is deferred by its identity, so it does not hold back the source's
// close for good.
func TestDynamiteJobsDefersAnUnreadPosting(t *testing.T) {
	for name, page := range map[string]func(*routedHTTP){
		"refused":     func(f *routedHTTP) { f.routeErr("/company/globex/", &StatusError{Code: 403}) },
		"no posting":  func(f *routedHTTP) { f.route("/company/globex/", "<html></html>") },
		"no employer": func(f *routedHTTP) { f.route("/company/globex/", dynamiteDetailHTML("Support Lead", "", `[]`, "")) },
	} {
		fake := (&routedHTTP{}).
			route("jobs-of-company.xml", urlsetXML(dynamiteJobA, dynamiteJobB)).
			route("/sitemap/index.xml", `<sitemapindex><sitemap><loc>`+dynamiteBase+`/sitemap/jobs-of-company.xml</loc></sitemap></sitemapindex>`).
			route("/company/acme/", dynamiteDetailHTML("Account Executive", "Acme Inc", `[]`, "FULL_TIME"))
		page(fake)
		jobs, err := NewDynamiteJobs(fake, fake).Fetch(context.Background(), CompanyEntry{})
		if err != nil {
			t.Fatalf("%s: Fetch: %v", name, err)
		}
		if left := jobsByID(jobs)["globex/support-lead"]; len(jobs) != 2 || !left.Deferred {
			t.Errorf("%s: got %+v, want the unread posting deferred", name, jobs)
		}
	}
}

// A 404 is the site's own "gone": the posting is dropped, neither stored nor kept open.
func TestDynamiteJobsDropsAGonePosting(t *testing.T) {
	fake := (&routedHTTP{}).
		route("jobs-of-company.xml", urlsetXML(dynamiteJobA)).
		route("/sitemap/index.xml", `<sitemapindex><sitemap><loc>`+dynamiteBase+`/sitemap/jobs-of-company.xml</loc></sitemap></sitemapindex>`).
		routeErr("/company/acme/", &StatusError{Code: 404})
	if jobs, err := NewDynamiteJobs(fake, fake).Fetch(context.Background(), CompanyEntry{}); err != nil || len(jobs) != 0 {
		t.Fatalf("got %+v, err %v; want no posting and no error", jobs, err)
	}
}

func TestDynamiteJobsSkipsTheSitesOwnProbePosting(t *testing.T) {
	probe := dynamiteBase + "/company/djauditprobe/remote-job/pentest-probe-job"
	fake := (&routedHTTP{}).
		route("jobs-of-company.xml", urlsetXML(dynamiteJobA, probe)).
		route("/sitemap/index.xml", `<sitemapindex><sitemap><loc>`+dynamiteBase+`/sitemap/jobs-of-company.xml</loc></sitemap></sitemapindex>`).
		route("/company/djauditprobe/", dynamiteDetailHTML("Pentest Probe Job, Remote Job", "DJ Audit Probe", `[]`, "")).
		route("/company/acme/", dynamiteDetailHTML("Account Executive, Remote Job", "Acme Inc", `[{"@type":"Country","name":"United States"}]`, "FULL_TIME"))
	jobs, err := NewDynamiteJobs(fake, fake).Fetch(context.Background(), CompanyEntry{Company: "Dynamite Jobs"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Company != "Acme Inc" {
		t.Fatalf("got %+v, want only the Acme posting", jobs)
	}
}

func TestDynamiteJobsProbeAloneIsNotAFailedCrawl(t *testing.T) {
	probe := dynamiteBase + "/company/djauditprobe/remote-job/pentest-probe-job"
	fake := (&routedHTTP{}).
		route("jobs-of-company.xml", urlsetXML(dynamiteJobA, probe)).
		route("/sitemap/index.xml", `<sitemapindex><sitemap><loc>`+dynamiteBase+`/sitemap/jobs-of-company.xml</loc></sitemap></sitemapindex>`).
		route("/company/djauditprobe/", dynamiteDetailHTML("Pentest Probe Job, Remote Job", "DJ Audit Probe", `[]`, ""))
	seen := func(id string) bool { return id == "acme/account-executive" }
	jobs, err := NewDynamiteJobs(fake, fake).(dynamitejobs).FetchNew(context.Background(), CompanyEntry{Company: "Dynamite Jobs"}, seen)
	if err != nil {
		t.Fatalf("a run whose only new candidate is the site's probe must not fail: %v", err)
	}
	if len(jobs) != 1 || !jobs[0].SeenRefresh {
		t.Fatalf("got %+v, want only the stored posting's liveness refresh", jobs)
	}
}

func TestDynamiteJobsJobID(t *testing.T) {
	for in, want := range map[string]string{
		dynamiteJobA:                                 "acme/account-executive",
		dynamiteJobA + "/":                           "acme/account-executive",
		dynamiteBase + "/company/acme":               "",
		dynamiteBase + "/skill/remote-b2b-jobs":      "",
		"https://example.com/company/a/remote-job/b": "",
	} {
		if got := dynamitejobsJobID(in); got != want {
			t.Errorf("dynamitejobsJobID(%q) = %q, want %q", in, got, want)
		}
	}
}
