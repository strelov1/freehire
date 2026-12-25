package sources

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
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

// A crawl that listed new postings and read none of them is broken, not quiet, so it fails with the
// last detail error — with a seen posting the listing refreshed as much as without one. The
// pipeline withholds a failed board from every close scope, so a refresh dropped with the error
// cannot cost a live posting its place.
func TestWorkdayFailsACrawlThatReadsNoneOfItsNewPostings(t *testing.T) {
	for name, seen := range map[string]func(string) bool{
		"with a seen refresh": seenOnly("/job/X/SEEN-1"),
		"all new":             func(string) bool { return false },
	} {
		t.Run(name, func(t *testing.T) {
			fake := failingDetailWorkday(503, 99)
			_, err := workday{http: fake}.FetchNew(context.Background(), workdayDetailEntry, seen)
			if err == nil || !strings.Contains(err.Error(), "read none") {
				t.Fatalf("FetchNew error = %v, want the read-none failure", err)
			}
			var se *StatusError
			if !errors.As(err, &se) || se.Code != 503 {
				t.Errorf("error = %v, want it to wrap the detail's 503", err)
			}
		})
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

// A body whose field has the wrong type fails the same way on every attempt, and the decoder has
// filled the other fields by then, so it is not retried into the same destination: one listing
// request fails the board.
func TestWorkdayDoesNotRetryAListingOfTheWrongTypes(t *testing.T) {
	fake := (&routedHTTP{}).route("/Careers/jobs", `{"total":"many","jobPostings":[]}`)
	if _, err := (workday{http: fake}).Fetch(context.Background(), workdayDetailEntry); err == nil {
		t.Fatal("Fetch: want the type mismatch to fail the board, got nil")
	}
	if fake.calls != 1 {
		t.Errorf("calls = %d, want 1 (a type mismatch is not retried)", fake.calls)
	}
}

// The same holds for a detail: one request. It was the board's only new posting, so the crawl
// read none of what it listed and fails with the type mismatch.
func TestWorkdayDoesNotRetryADetailOfTheWrongTypes(t *testing.T) {
	fake := (&routedHTTP{}).
		route("/Careers/jobs", `{"total":1,"jobPostings":[{"title":"Engineer","externalPath":"/job/X/JR-1"}]}`).
		route("/job/X/JR-1", `{"jobPostingInfo":{"title":"Engineer","jobDescription":"<p>x</p>","location":5}}`)
	_, err := (workday{http: fake}).Fetch(context.Background(), workdayDetailEntry)
	var typeErr *json.UnmarshalTypeError
	if !errors.As(err, &typeErr) {
		t.Fatalf("Fetch error = %v, want the read-none failure wrapping the type mismatch", err)
	}
	if fake.calls != 2 {
		t.Errorf("calls = %d, want 2 (one listing, one detail, no retry)", fake.calls)
	}
}

// workdayRetryable keeps everything isRefusedOrTransient retries but a type mismatch.
func TestWorkdayRetryable(t *testing.T) {
	var typeErr error = &json.UnmarshalTypeError{Value: "number", Field: "location"}
	var syntaxErr error
	if err := json.Unmarshal([]byte(`<html>`), &struct{}{}); err != nil {
		syntaxErr = err
	}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"429", &StatusError{Code: 429}, true},
		{"403", &StatusError{Code: 403}, true},
		{"503", &StatusError{Code: 503}, true},
		{"404", &StatusError{Code: 404}, false},
		{"network", errors.New("connection reset by peer"), true},
		{"syntax", fmt.Errorf("sources: decode x: %w", syntaxErr), true},
		{"type mismatch", fmt.Errorf("sources: decode x: %w", typeErr), false},
		{"cancelled", context.Canceled, false},
	} {
		if got := workdayRetryable(tc.err); got != tc.want {
			t.Errorf("%s: workdayRetryable(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}
}
