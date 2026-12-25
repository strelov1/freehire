package sources

import (
	"context"
	"testing"
)

func TestWorkingNomadsFetchMaps(t *testing.T) {
	feed := `[
{"url":"https://www.workingnomads.com/job/go/1663269/","title":"Senior React Native Developer","description":"<p>Build apps.</p>","company_name":"Lemon.io","category_name":"Development","tags":"react native,react,nodejs","location":"Europe, North America","pub_date":"2026-06-12T11:32:31-04:00"},
{"url":"https://www.workingnomads.com/about/","title":"No numeric id","company_name":"Nope"}
]`
	fake := (&routedHTTP{}).route("exposed_jobs", feed)
	jobs, err := NewWorkingNomads(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1 (no-id posting dropped)", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "1663269" {
		t.Errorf("ExternalID = %q, want 1663269 (parsed from URL)", j.ExternalID)
	}
	if j.Company != "Lemon.io" || j.Title != "Senior React Native Developer" {
		t.Errorf("bad mapping: %+v", j)
	}
	if j.URL != "https://www.workingnomads.com/job/go/1663269/" || j.Location != "Europe, North America" {
		t.Errorf("URL=%q Location=%q", j.URL, j.Location)
	}
	if !j.Remote || j.WorkMode != "remote" {
		t.Errorf("Remote=%v WorkMode=%q, want remote (workingnomads is remote-only)", j.Remote, j.WorkMode)
	}
	if j.PostedAt == nil {
		t.Error("PostedAt nil, want parsed RFC3339")
	}
}
