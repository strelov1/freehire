package sources

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPublicBoardParsers(t *testing.T) {
	t.Run("JobMesh primary apply link", func(t *testing.T) {
		root := publicBoardHTML(t, `
			<a href="https://example.com/ignore">Explore jobs</a>
			<a href="https://example.com/jobs?id=42"> Apply at <!-- -->Example</a>`)
		if got := jobMeshApplyURL(root); got != "https://example.com/jobs?id=42" {
			t.Fatalf("Apply URL = %q", got)
		}
	})

	t.Run("Aarivi public job and preview", func(t *testing.T) {
		const loc = "https://aarivi.com/job/platform-engineer-at-example-123456789a"
		const page = `<script id="__PUBLIC_PAGE__" type="application/json">{
			"kind":"job","job":{"code":"123456789a","title":"Platform Engineer","company":"Example",
			"location":"Athens, Greece","country":"Greece","overview":"Public preview",
			"workMode":"Remote","postedAt":1767225600000,"closed":false}}
			</script>`
		job, ok, err := parseAariviPosting(publicBoardHTML(t, page), loc)
		if err != nil || !ok || job.Company != "Example" || job.Description != "Public preview" ||
			job.PostedAt == nil || job.WorkMode != "remote" || job.ExternalApplyURL != "" {
			t.Fatalf("unexpected public posting: %+v, %t, %v", job, ok, err)
		}
		closed := strings.Replace(page, `"closed":false`, `"closed":true`, 1)
		if _, ok, err := parseAariviPosting(publicBoardHTML(t, closed), loc); err != nil || ok {
			t.Fatalf("closed posting: ok=%v err=%v", ok, err)
		}
	})

	t.Run("TechReferrals employer distinct from author", func(t *testing.T) {
		const loc = "https://techreferrals.in/p/00000000-0000-0000-0000-000000000001"
		root := publicBoardHTML(t, `
			<script type="application/ld+json">{
			"@type":"SocialMediaPosting","url":"`+loc+`","headline":"Backend Developer at Example",
			"description":"Build and maintain APIs.","datePublished":"2026-01-01",
			"author":{"name":"A referrer"},"about":{"name":"Example"}}</script>
			<div><h1>Backend Developer<span> at Example</span></h1><a href="/city/noida">Noida</a></div>`)
		job, ok, err := parseTechReferral(root, loc)
		if err != nil || !ok || job.Title != "Backend Developer" || job.Company != "Example" ||
			job.Location != "Noida" || job.Description != "Build and maintain APIs." {
			t.Fatalf("unexpected referral: %+v, %t, %v", job, ok, err)
		}
	})

	t.Run("TechReferrals job posting", func(t *testing.T) {
		const loc = "https://techreferrals.in/p/00000000-0000-0000-0000-000000000002"
		root := publicBoardHTML(t, `<script type="application/ld+json">{
			"@type":"JobPosting","title":"Lead Designer","hiringOrganization":{"name":"Example"},
			"jobLocation":{"address":{"addressCountry":"IN","addressLocality":"Bangalore"}},
			"description":"Design reliable user interfaces."}</script>`)
		board := newTechReferrals(nil).(techReferrals)
		job, ok, err := board.parsePosting(root, loc)
		if err != nil || !ok || job.Company != "Example" || job.Title != "Lead Designer" ||
			job.Location != "Bangalore" || job.Description != "Design reliable user interfaces." {
			t.Fatalf("unexpected job posting: %+v, %t, %v", job, ok, err)
		}
	})

	t.Run("RemJobs worldwide preview", func(t *testing.T) {
		const path = "/job/example/software-engineer-0000000000000001"
		card := func(path, place string) string {
			return `<li>
			<h3><a href="` + path + `">Software Engineer</a></h3><p title="Example · IT"><span>Example</span><span> · </span><span>IT</span></p>
			<span class="rounded bg-chip">Software engineering</span>
			<p><span>` + place + `<span><svg></svg><time dateTime="2026-01-01T13:00:00Z">today</time></span></span></p>
			</li>`
		}
		const place = `<span title="Remote, Worldwide"><svg></svg><span>Remote, Worldwide</span></span>`
		root := publicBoardHTML(t, `<ul>`+card(path, place)+
			card("/job/example/unplaced-0000000000000002", "Remote")+`</ul>`)
		jobs := parseRemJobs(root)
		if len(jobs) != 2 || !jobs[1].Unreadable || jobs[1].ExternalID != "0000000000000002" {
			t.Fatalf("parsed %+v, want one job and an unreadable card without a place", jobs)
		}
		job := jobs[0]
		if job.ExternalID != "0000000000000001" || job.URL != remJobsOrigin+path || job.Company != "Example" ||
			job.Location != "Remote, Worldwide" || job.PostedAt == nil || !job.Remote || job.ExternalApplyURL != "" ||
			job.Description != "<p>Software Engineer at Example · Remote, Worldwide · Software engineering</p>" {
			t.Fatalf("unexpected preview: %+v", job)
		}

		hub := (&routedHTTP{}).route("/jobs/remote", `<ul>`+card(path, "Remote")+`</ul>`)
		if jobs, err := (remJobs{http: hub}).Fetch(context.Background(), CompanyEntry{}); err == nil {
			t.Fatalf("a hub with no readable card: got %+v and no error", jobs)
		}

		hubs := (&routedHTTP{}).
			route("/jobs/remote/worldwide", `<ul>`+card(path, place)+`</ul>`).
			route("/jobs/remote", `<ul>`+card(path, "Remote")+card("/job/example/placed-0000000000000003", place)+`</ul>`)
		jobs, err := (remJobs{http: hubs}).Fetch(context.Background(), CompanyEntry{})
		if err != nil || len(jobs) != 2 || jobs[0].Unreadable || jobs[0].Location != "Remote, Worldwide" {
			t.Fatalf("a card one hub shows without a place and the next shows whole: got %+v, %v", jobs, err)
		}
	})
}

func publicBoardHTML(t *testing.T, body string) *html.Node {
	t.Helper()
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return root
}
