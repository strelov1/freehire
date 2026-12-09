package sources

import (
	"context"
	"errors"
	"net/http"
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

func TestStaffAMKeepsListedPostingsWhenDetailsFail(t *testing.T) {
	fake := (&routedHTTP{}).
		route("/en/company/softconstruct", `<a class="jc-cover" href="/en/jobs/data/live"></a>
			<a class="jc-cover" href="/en/jobs/data/refused"></a>
			<a class="jc-cover" href="/en/jobs/data/changed"></a>
			<a class="jc-cover" href="/en/jobs/data/gone"></a>`).
		route("/en/jobs/data/live", `<script type="application/ld+json">{"@type":"JobPosting","title":"Data Engineer",
			"description":"Build pipelines.","hiringOrganization":{"sameAs":"https://staff.am/company/softconstruct"}}</script>`).
		routeErr("/en/jobs/data/refused", &StatusError{Code: http.StatusTooManyRequests}).
		route("/en/jobs/data/changed", `<main>Posting unavailable</main>`).
		routeErr("/en/jobs/data/gone", &StatusError{Code: http.StatusGone})
	src := NewStaffAM(fake)
	jobs, err := src.Fetch(context.Background(), CompanyEntry{Board: "softconstruct", Company: "SoftConstruct"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("jobs = %+v, want one readable posting and two unreadable markers", jobs)
	}
	byID := make(map[string]Job, len(jobs))
	for _, job := range jobs {
		byID[job.ExternalID] = job
	}
	if byID["data/live"].Title != "Data Engineer" || byID["data/live"].Unreadable {
		t.Errorf("live = %+v", byID["data/live"])
	}
	for _, id := range []string{"data/refused", "data/changed"} {
		job := byID[id]
		if !job.Unreadable || job.Company != "SoftConstruct" || job.URL != "https://staff.am/en/jobs/"+id {
			t.Errorf("%s = %+v, want unreadable marker", id, job)
		}
	}
}

func TestStaffAMRequiresAnExplicitEmptyListing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		list    string
		wantErr bool
	}{
		{name: "empty", list: `<meta property="og:url" content="https://staff.am/company/renderforest">
			<span class="co-empty-text">No active jobs</span>`},
		{name: "changed markup", list: `<meta property="og:url" content="https://staff.am/company/renderforest">`, wantErr: true},
		{name: "incorrect company", list: `<meta property="og:url" content="https://staff.am/company/other">
			<span class="co-empty-text">No active jobs</span>`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := (&routedHTTP{}).route("/en/company/renderforest", tc.list)
			jobs, err := NewStaffAM(fake).Fetch(context.Background(), CompanyEntry{Board: "renderforest", Company: "Renderforest"})
			if (err != nil) != tc.wantErr || len(jobs) != 0 {
				t.Fatalf("Fetch = (%+v, %v), want no jobs and error=%t", jobs, err, tc.wantErr)
			}
		})
	}
}

func TestStaffAMPropagatesDetailAdmissionRefusal(t *testing.T) {
	refused := errors.New("rate: Wait(n=1) would exceed context deadline")
	fake := (&routedHTTP{}).
		route("/en/company/softconstruct", `<a class="jc-cover" href="/en/jobs/data/engineer"></a>`).
		routeErr("/en/jobs/data/engineer", refused)
	_, err := NewStaffAM(fake).Fetch(context.Background(), CompanyEntry{Board: "softconstruct", Company: "SoftConstruct"})
	if !errors.Is(err, refused) {
		t.Fatalf("Fetch error = %v, want rate limiter refusal", err)
	}
}
