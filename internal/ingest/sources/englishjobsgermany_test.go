package sources

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestEnglishJobsGermanyFetch(t *testing.T) {
	const id = "000000000000000000000001"
	const postingURL = "https://englishjobsgermany.com/jobs/" + id
	fake := &sitemapBoardFake{
		t:   t,
		dir: "englishjobsgermany",
		files: map[string]string{
			englishJobsGermanySitemapURL: "sitemap.xml",
			postingURL:                   "posting.html",
		},
	}
	source := NewEnglishJobsGermany(fake).(englishJobsGermany)
	source.limiter = noWait{}
	ctx := context.Background()
	jobs, err := source.Fetch(ctx, CompanyEntry{})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("Fetch = %d jobs, %v; want one job", len(jobs), err)
	}
	job := jobs[0]
	if job.ExternalID != id || job.URL != postingURL || job.ExternalApplyURL != "" {
		t.Fatalf("unexpected job identity or apply destination: %+v", job)
	}
	if job.Title != "Backend Engineer" || job.Company != "Example GmbH" {
		t.Fatalf("unexpected job title or employer: %+v", job)
	}
	if job.Location != "Berlin" || !slices.Equal(job.Countries, []string{"de"}) {
		t.Fatalf("unexpected location: %q, %v", job.Location, job.Countries)
	}
	if !strings.Contains(job.Description, "Build and maintain the API.") || job.EmploymentType != "full_time" {
		t.Fatalf("unexpected description or employment type: %+v", job)
	}
	if !slices.Equal(fake.got, []string{englishJobsGermanySitemapURL, postingURL}) {
		t.Fatalf("unexpected requests: %v", fake.got)
	}

	fake.got = nil
	jobs, err = source.FetchNew(ctx, CompanyEntry{}, func(seenID string) bool { return seenID == id })
	if err != nil || len(jobs) != 1 || !jobs[0].SeenRefresh || jobs[0].ExternalID != id {
		t.Fatalf("FetchNew = %+v, %v; want a refresh of %s", jobs, err, id)
	}
	if !slices.Equal(fake.got, []string{englishJobsGermanySitemapURL}) {
		t.Fatalf("refresh fetched more than the sitemap: %v", fake.got)
	}
}
