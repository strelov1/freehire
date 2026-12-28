package sources

import (
	"context"
	"testing"
)

func TestRemotiveFetchSingleRequestAndMaps(t *testing.T) {
	feed := `{"jobs":[
{"id":2090991,"url":"https://remotive.com/remote-jobs/software-development/frontend-developer-2090991","title":"Frontend Developer","company_name":"Quinncia Inc","category":"Software Development","job_type":"full_time","publication_date":"2026-06-16T06:59:30","candidate_required_location":"Worldwide","description":"<p>Build UIs.</p>"},
{"id":0,"company_name":"NoID","title":"skip"}
]}`
	fake := (&routedHTTP{}).route("remote-jobs", feed)
	jobs, err := NewRemotive(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if fake.calls != 1 {
		t.Errorf("made %d requests, want exactly 1 (rate-limited API, no pagination)", fake.calls)
	}
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs, want 1 (zero-id dropped)", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "2090991" || j.Company != "Quinncia Inc" || j.Title != "Frontend Developer" {
		t.Errorf("bad mapping: %+v", j)
	}
	if j.Location != "Worldwide" || !j.Remote || j.WorkMode != "remote" {
		t.Errorf("Location=%q Remote=%v WorkMode=%q", j.Location, j.Remote, j.WorkMode)
	}
	if j.PostedAt == nil {
		t.Error("PostedAt nil, want parsed zoneless ISO timestamp")
	}
}
