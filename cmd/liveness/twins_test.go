package main

import "testing"

// twinIdentity must produce exactly the native row's stored dedup key, read from the URL
// alone, and nothing for a URL that names no stored identity.
func TestTwinIdentity(t *testing.T) {
	cases := []struct{ name, raw, want string }{
		{"ashby", "https://jobs.ashbyhq.com/ornn/12345678-1234-1234-1234-123456789abc?utm_source=telegram", "ashby|ornn:12345678-1234-1234-1234-123456789abc"},
		{"lever apply path", "https://jobs.lever.co/offchainlabs/52c01c91-915c-4076-98f5-000000000000/apply", "lever|offchainlabs:52c01c91-915c-4076-98f5-000000000000"},
		{"greenhouse", "https://job-boards.greenhouse.io/alpaca/jobs/5745893004", "greenhouse|alpaca:5745893004"},
		{"smartrecruiters", "https://jobs.smartrecruiters.com/BHFT/744000139104759-senior-compliance-officer", "smartrecruiters|BHFT:744000139104759"},
		{"smartrecruiters bare id behind a locale", "https://jobs.smartrecruiters.com/ni/BHFT/744000139104759", "smartrecruiters|BHFT:744000139104759"},
		{"teamtailor application page", "https://acme.teamtailor.com/jobs/1234567/apply", "teamtailor|acme.teamtailor.com:1234567"},
		{"teamtailor board is the host", "https://acme.teamtailor.com/jobs/1234567-senior-engineer", "teamtailor|acme.teamtailor.com:1234567"},
		{"google careers posting with a slug", "https://www.google.com/about/careers/applications/jobs/results/132507027548054214-software-engineer-iii?location=Zurich", "google|:132507027548054214"},
		{"google careers posting without a slug", "https://www.google.com/about/careers/applications/jobs/results/139289021426606790", "google|:139289021426606790"},
		// Unresolvable: no twin can be looked up, so the relay stays with the age rule.
		{"recruitee url carries only a slug", "https://acme.recruitee.com/o/senior-engineer-abc123", ""},
		{"a telegram post", "https://t.me/jobs/7", ""},
		{"an ashby board listing", "https://jobs.ashbyhq.com/ornn", ""},
		{"an employer site", "https://www.acme.com/careers/123", ""},
		{"the google careers results listing", "https://www.google.com/about/careers/applications/jobs/results/?q=engineer", ""},
		{"a google careers page that is not a posting", "https://www.google.com/about/careers/applications/jobs/results/123-x/apply", ""},
		{"empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := twinIdentity(c.raw); got != c.want {
				t.Errorf("twinIdentity(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}
