package sources

import (
	"context"
	"errors"
	"strings"
	"testing"
)

var workdayDetailEntry = CompanyEntry{Company: "Acme", Provider: "workday", Board: "acme.wd1.myworkdayjobs.com/Careers"}

// One failed detail skips that posting only: JR-2 has no detail route, so every attempt at it
// fails, and JR-1 still comes through.
func TestWorkdayFetchSkipsFailedDetail(t *testing.T) {
	fake := (&routedHTTP{}).
		route("/Careers/jobs", `{"total": 2, "jobPostings": [
			{"title": "Engineer", "externalPath": "/job/X/JR-1", "locationsText": "Berlin"},
			{"title": "Broken", "externalPath": "/job/Y/JR-2", "locationsText": "NYC"}
		]}`).
		route("/job/X/JR-1", `{"jobPostingInfo": {"title": "Engineer", "jobDescription": "<p>ok</p>", "location": "Berlin"}}`)

	jobs, err := workday{http: fake}.Fetch(context.Background(), workdayDetailEntry)
	if err != nil {
		t.Fatalf("Fetch should not abort the board on one failed detail: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "/job/X/JR-1" {
		t.Fatalf("want only JR-1 to survive, got %d jobs", len(jobs))
	}
}

// failingDetailWorkday lists one seen and one new posting, failing the new one's detail GET with
// code the first fails times.
func failingDetailWorkday(code, fails int) *rateLimitedWorkday {
	return &rateLimitedWorkday{
		routedHTTP: (&routedHTTP{}).route("NEW-2", workdayDetailBody("Data Engineer")),
		listBody: `{"total":2,"jobPostings":[
			{"title":"Engineer","externalPath":"/job/X/SEEN-1","locationsText":"Berlin"},
			{"title":"Data Engineer","externalPath":"/job/Y/NEW-2","locationsText":"Berlin"}
		]}`,
		getFailCode: code,
		getFails:    fails,
	}
}

func seenOnly(id string) func(string) bool { return func(ext string) bool { return ext == id } }

// The fingerprint transport retries nothing, so a passing 5xx on a detail is the adapter's to
// retry, as the shared client used to do for it.
func TestWorkdayRetriesATransientDetailFailure(t *testing.T) {
	fake := failingDetailWorkday(503, 1)
	jobs, err := workday{http: fake}.FetchNew(context.Background(), workdayDetailEntry, seenOnly("/job/X/SEEN-1"))
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2 (the seen refresh and the new posting read on the retry)", len(jobs))
	}
}

// A crawl that listed new postings and read none of them must fail, or the pipeline records a
// board it learned nothing new from as crawled. The error carries the last detail failure.
func TestWorkdayFailsACrawlThatReadsNoneOfItsNewPostings(t *testing.T) {
	fake := failingDetailWorkday(503, 99)
	_, err := workday{http: fake}.FetchNew(context.Background(), workdayDetailEntry, seenOnly("/job/X/SEEN-1"))
	if err == nil || !strings.Contains(err.Error(), "read none") {
		t.Fatalf("FetchNew error = %v, want the read-none failure", err)
	}
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 503 {
		t.Errorf("error = %v, want it to wrap the detail's 503", err)
	}
}

// A posting the platform answers gone (404) is an answer, not a failed read: a crawl whose only
// new posting turned out gone succeeds with the seen refresh.
func TestWorkdayCountsAGonePostingAsRead(t *testing.T) {
	fake := failingDetailWorkday(404, 99)
	jobs, err := workday{http: fake}.FetchNew(context.Background(), workdayDetailEntry, seenOnly("/job/X/SEEN-1"))
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 1 || !jobs[0].SeenRefresh {
		t.Fatalf("jobs = %+v, want only the seen refresh", jobs)
	}
}
