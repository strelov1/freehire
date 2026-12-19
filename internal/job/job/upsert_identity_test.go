package job_test

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/platform/db"
)

// A LinkedIn write is validated before the transaction is used, so the refusals need no
// database: a URL that is not LinkedIn's own, or whose posting id disagrees with the external
// id, must never be stored under LinkedIn's identity. The success path takes a lock and is
// covered by the integration suite.
func TestResolveUpsertIdentity_RefusesAnInvalidLinkedInPosting(t *testing.T) {
	cases := map[string]db.UpsertJobParams{
		"http scheme":              {Source: "linkedin", URL: "http://www.linkedin.com/jobs/view/123/", ExternalID: "123"},
		"user info":                {Source: "linkedin", URL: "https://user:pass@www.linkedin.com/jobs/view/123/", ExternalID: "123"},
		"explicit port":            {Source: "linkedin", URL: "https://www.linkedin.com:8443/jobs/view/123/", ExternalID: "123"},
		"foreign host":             {Source: "linkedin", URL: "https://evil.example/jobs/view/123/", ExternalID: "123"},
		"linkedin.com as a prefix": {Source: "linkedin", URL: "https://linkedin.com.evil.example/jobs/view/123/", ExternalID: "123"},
		"linkedin.com as a suffix": {Source: "linkedin", URL: "https://notlinkedin.com/jobs/view/123/", ExternalID: "123"},
		"not a posting path":       {Source: "linkedin", URL: "https://www.linkedin.com/company/acme/", ExternalID: "123"},
		"empty id":                 {Source: "linkedin", URL: "https://www.linkedin.com/jobs/view/", ExternalID: "123"},
		"non-numeric id":           {Source: "linkedin", URL: "https://www.linkedin.com/jobs/view/12ab/", ExternalID: "12ab"},
		"id differs from external": {Source: "linkedin", URL: "https://www.linkedin.com/jobs/view/123/", ExternalID: "ai-engineer:456"},
		"unparsable url":           {Source: "linkedin", URL: "https://www.linkedin.com/%zz", ExternalID: "123"},
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := job.ResolveUpsertIdentity(context.Background(), nil, p); err == nil {
				t.Errorf("ResolveUpsertIdentity(%q, %q) = nil error, want a refusal", p.URL, p.ExternalID)
			}
		})
	}
}

func TestResolveUpsertIdentity_LeavesOtherSourcesUnchanged(t *testing.T) {
	p := db.UpsertJobParams{Source: "greenhouse", URL: "https://evil.example/jobs/view/abc", ExternalID: "acme:1"}
	got, err := job.ResolveUpsertIdentity(context.Background(), nil, p)
	if err != nil {
		t.Fatalf("ResolveUpsertIdentity: %v", err)
	}
	if got.Source != p.Source || got.URL != p.URL || got.ExternalID != p.ExternalID {
		t.Errorf("params = %+v, want unchanged %+v", got, p)
	}
}
