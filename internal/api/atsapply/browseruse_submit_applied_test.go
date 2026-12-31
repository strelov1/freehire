package atsapply

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// The agent's verdict is its marker line and nothing else in the report: a question about
// earlier applications carries the same words as the form turning a duplicate away, and reading
// one as the other would record an application nobody holds.
func TestSubmit_OnlyTheMarkerSaysAlreadyApplied(t *testing.T) {
	t.Setenv("AUTO_APPLY_BROWSERUSE_ENFORCE", "1")
	for _, tc := range []struct {
		report string
		want   autoapply.SubmitStatus
	}{
		{"I pressed submit once.\nALREADY_APPLIED: You already applied for this job.", autoapply.StatusAlreadyApplied},
		{"PARKED: Have you already applied for this job? | no value was given for this question", autoapply.StatusParked},
		{"PARKED: The site said \"You already applied for this job.\"", autoapply.StatusParked},
		// A marker quoting nothing shows nothing the agent saw.
		{"ALREADY_APPLIED:", autoapply.StatusUnconfirmed},
	} {
		url, _ := newFakeBrowserUseServer(t, tc.report)
		c := (&Client{fetchers: map[string]applyform.Fetcher{"ashby": fakeAshbyFetcher{}}}).
			WithBrowserUse(newTestBrowserUseExecutor(url))

		result, err := c.Submit(context.Background(), autoapply.Claimed{
			Provider: "ashby", ExternalID: "example:123", JobURL: "https://jobs.ashbyhq.com/example/123",
		}, map[string]string{"email": "ada@example.com"})
		if err != nil {
			t.Fatalf("Submit(%q): %v", tc.report, err)
		}
		if result.Status != tc.want {
			t.Errorf("Submit(%q) = %+v, want %s", tc.report, result, tc.want)
		}
	}
}

// A form that asked for an emailed code can turn the application away as a duplicate only once
// the code is in, which is the follow-up's turn: its task has to offer the answer.
func TestSubmit_ACodeFollowUpCanAnswerAlreadyApplied(t *testing.T) {
	srv := &fakeSessionServer{results: []string{"NEEDS_EMAIL_CODE", "ALREADY_APPLIED: You already applied for this job."}}
	e := newCodeExecutor(t, srv, &fakeCodes{connected: true, code: "AAAABBBB", arriveOn: 1})

	result, _, err := e.submit(context.Background(), greenhouseClaim, Plan{}, nil, "https://job-boards.greenhouse.io/acme/jobs/1", nil)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if result.Status != autoapply.StatusAlreadyApplied {
		t.Errorf("result = %+v, want already applied", result)
	}
	if follow := srv.bodies[1]["task"].(string); !strings.Contains(follow, string(outcomeAlreadyApplied)+":") {
		t.Errorf("follow-up task does not offer %s:\n%s", outcomeAlreadyApplied, follow)
	}
}
