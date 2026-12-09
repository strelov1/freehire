package sources

import (
	"context"
	"testing"
)

func TestEmployerCareersFetchFollowsOnlyCompanyVacancyLinks(t *testing.T) {
	pages := (&routedHTTP{}).
		route("/career/ai-engineer/", `<div class="hero"><h1>AI Engineer</h1><div class="categorylist"><span>Remote</span><span>Engineering</span></div></div>
			<div class="main-content"><p>Build software.</p></div>`).
		route("/career/", `<div class="vacancy-wrap">
			<a class="svl" href="/career/ai-engineer/">AI Engineer</a>
			<a class="svl" href="https://example.net/career/not-ours/">Other employer</a>
			<a class="svl" href="/contact/">Contact</a></div>`)
	src := All(staffAMHTTPFake{pages: pages})["employercareers"]
	if src == nil {
		t.Fatal("employer careers is absent from the ingest registry")
	}
	jobs, err := src.Fetch(context.Background(), CompanyEntry{
		Board: "unicsoft", Provider: "employercareers", Company: "Unicsoft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %+v, want one job", jobs)
	}
	job := jobs[0]
	if job.URL != "https://unicsoft.com/career/ai-engineer/" || job.ExternalID != "ai-engineer" ||
		job.Title != "AI Engineer" || job.Description != "<p>Build software.</p>" || job.Location != "Remote" || !job.Remote {
		t.Errorf("job = %+v", job)
	}
}

func TestEmployerCareersReadsBanubaInlineVacancies(t *testing.T) {
	pages := (&routedHTTP{}).route("/careers", `<section id="faq">
		<div class="faq__title">Open vacancies</div>
		<li class="faq-item"><button class="faq-item__header">Business Development Manager | Remote</button>
			<div class="faq-item__text"><p>Build partnerships.</p></div></li>
		<li class="faq-item"><button class="faq-item__header">Data Engineer | Remote</button></li></section>
		<section id="form">Submit your CV</section>`)
	src := All(staffAMHTTPFake{pages: pages})["employercareers"]
	jobs, err := src.Fetch(context.Background(), CompanyEntry{
		Board: "banuba", Provider: "employercareers", Company: "Banuba",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || jobs[0].Title != "Business Development Manager" || !jobs[0].Remote ||
		jobs[0].URL != "https://www.banuba.com/careers#faq" {
		t.Fatalf("jobs = %+v, want the remote vacancy and an unreadable marker", jobs)
	}
	if marker := jobs[1]; !marker.Unreadable || marker.ExternalID != "data-engineer" || marker.Company != "Banuba" {
		t.Errorf("marker = %+v, want unreadable Data Engineer posting", marker)
	}
}
