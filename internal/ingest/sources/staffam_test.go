package sources

import (
	"context"
	"testing"

	"golang.org/x/net/html"
)

type staffAMHTTPFake struct {
	HTTPClient
	pages *routedHTTP
}

func (f staffAMHTTPFake) GetHTML(ctx context.Context, url string) (*html.Node, error) {
	return f.pages.GetHTML(ctx, url)
}

func TestStaffAMFetchOnlyEmployerVacancies(t *testing.T) {
	list := `<article class="jc-card"><a class="jc-cover" href="/en/jobs/data/engineer"></a></article>
		<article class="jc-card"><a class="jc-cover" href="/en/jobs/data/other"></a></article>
		<a href="/en/jobs/data/recommended">Recommendation</a>`
	detail := func(employer string) string {
		return `<script type="application/ld+json">{"@type":"JobPosting","title":"Data Engineer",
		"description":"<p>Preview only.</p>","validThrough":"2099-12-25T00:00:00Z","employmentType":"Full time",
		"hiringOrganization":{"name":"SoftConstruct","sameAs":"https://staff.am/company/` + employer + `"},
		"jobLocation":{"address":{"addressLocality":"Yerevan","addressCountry":"AM"}}}</script><div class="jv-body"><p>Build pipelines.</p></div>`
	}
	fake := (&routedHTTP{}).
		route("/en/company/softconstruct", list).
		route("/en/jobs/data/engineer", detail("softconstruct")).
		route("/en/jobs/data/other", detail("different"))
	src := All(staffAMHTTPFake{pages: fake})["staffam"]
	if src == nil {
		t.Fatal("staffam is absent from the ingest registry")
	}
	jobs, err := src.Fetch(context.Background(), CompanyEntry{
		Board: "softconstruct", Company: "SoftConstruct", Provider: "staffam",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %+v, want only the employer's listing", jobs)
	}
	job := jobs[0]
	if job.Title != "Data Engineer" || job.Company != "SoftConstruct" || job.Location != "Yerevan, AM" ||
		job.URL != "https://staff.am/en/jobs/data/engineer" || job.Description != "<p>Build pipelines.</p>" {
		t.Errorf("job = %+v", job)
	}
}
