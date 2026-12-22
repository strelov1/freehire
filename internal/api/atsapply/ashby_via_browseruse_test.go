package atsapply

import (
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
)

// The agent carries the applicant's answers and résumé, so for Ashby it opens the posting on
// Ashby's own board, rebuilt from the id. The stored URL can be the employer's own careers
// page, which ingest puts there when the board's Ashby-hosted site is off.
func TestCloudAgentOpensAshbysOwnPostingPage(t *testing.T) {
	for _, tc := range []struct{ name, externalID, jobURL, want string }{
		{"hosted", "acme:abc-123", "https://jobs.ashbyhq.com/Acme/abc-123", "https://jobs.ashbyhq.com/acme/abc-123"},
		{"moved to the careers page", "acme:abc-123", "https://acme.example/careers?ashby_jid=abc-123", "https://jobs.ashbyhq.com/acme/abc-123"},
		{"no stored URL", "acme:abc-123", "", "https://jobs.ashbyhq.com/acme/abc-123"},
		{"escaped board", "stony%20creek%20homes:abc-123", "https://jobs.ashbyhq.com/stony%20creek%20homes/abc-123", "https://jobs.ashbyhq.com/stony%20creek%20homes/abc-123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := agentTargetURL(autoapply.Claimed{Provider: "ashby", ExternalID: tc.externalID, JobURL: tc.jobURL})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("agentTargetURL = %q, want %q", got, tc.want)
			}
		})
	}

	if got, err := agentTargetURL(autoapply.Claimed{Provider: "ashby", ExternalID: "abc-123", JobURL: "https://acme.example/careers"}); err == nil {
		t.Errorf("agentTargetURL = %q for an id with no board, want an error", got)
	}
}
