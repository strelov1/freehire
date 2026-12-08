package atsboard

import "testing"

// PostingID feeds a harvest's expect_id, so it must read the id where the ingest adapter reads
// it (the stored external_id) and nowhere else: a shape that merely looks like an id elsewhere
// on the URL would vouch for a posting the board does not carry.
func TestPostingID(t *testing.T) {
	cases := []struct {
		name, source, raw, want string
	}{
		// ashby / lever: <board>/<uuid>
		{"ashby vacancy", "ashby", "https://jobs.ashbyhq.com/ornn/12345678-1234-1234-1234-123456789abc?utm_source=x&v=1", "12345678-1234-1234-1234-123456789abc"},
		{"lever vacancy", "lever", "https://jobs.lever.co/offchainlabs/52c01c91-915c-4076-98f5-000000000000/apply", "52c01c91-915c-4076-98f5-000000000000"},
		{"lever eu host", "lever", "https://jobs.eu.lever.co/coinspaid/244123b5-ffbb-4076-98f5-000000000000", "244123b5-ffbb-4076-98f5-000000000000"},
		{"uuid kept in its own case", "ashby", "https://jobs.ashbyhq.com/ornn/12345678-1234-1234-1234-123456789ABC", "12345678-1234-1234-1234-123456789ABC"},
		{"ashby board listing carries no posting", "ashby", "https://jobs.ashbyhq.com/blitzy", ""},
		{"ashby slug is not a uuid", "ashby", "https://jobs.ashbyhq.com/blitzy/senior-engineer", ""},
		{"lever truncated uuid", "lever", "https://jobs.lever.co/acme/52c01c91-915c", ""},
		// greenhouse: <board>/jobs/<number>, or the embed's token
		{"greenhouse vacancy", "greenhouse", "https://job-boards.greenhouse.io/alpaca/jobs/5745893004?utm=x#top", "5745893004"},
		{"greenhouse eu board", "greenhouse", "https://job-boards.eu.greenhouse.io/lionhires/jobs/4941013101", "4941013101"},
		{"greenhouse embed token", "greenhouse", "https://job-boards.greenhouse.io/embed/job_app?for=acme&token=5745893004", "5745893004"},
		{"greenhouse board listing carries no posting", "greenhouse", "https://job-boards.greenhouse.io/alpaca", ""},
		{"greenhouse id under another word is not read", "greenhouse", "https://job-boards.greenhouse.io/alpaca/other/5745893004", ""},
		{"greenhouse token that is not a number", "greenhouse", "https://job-boards.greenhouse.io/embed/job_app?token=abc", ""},
		// smartrecruiters: <board>/<id>-<title slug>, the id numeric or a UUID
		{"smartrecruiters numeric id", "smartrecruiters", "https://jobs.smartrecruiters.com/BHFT/744000139104759-senior-compliance-officer?utm=x", "744000139104759"},
		{"smartrecruiters uuid id", "smartrecruiters", "https://jobs.smartrecruiters.com/ni/BHFT/6fc8fa0d-1447-4887-9bae-945406ca8500-talent-acquisition-manager", "6fc8fa0d-1447-4887-9bae-945406ca8500"},
		{"smartrecruiters uuid whose first group is all digits", "smartrecruiters", "https://jobs.smartrecruiters.com/BHFT/12345678-1447-4887-9bae-945406ca8500-talent-acquisition-manager", "12345678-1447-4887-9bae-945406ca8500"},
		{"smartrecruiters numeric id without a slug", "smartrecruiters", "https://jobs.smartrecruiters.com/BHFT/744000139104759", "744000139104759"},
		{"smartrecruiters one-click publication uuid is not the posting id", "smartrecruiters", "https://jobs.smartrecruiters.com/oneclick-ui/company/BHFT/publication/6fc8fa0d-1447-4887-9bae-945406ca8500", ""},
		{"smartrecruiters board listing carries no posting", "smartrecruiters", "https://jobs.smartrecruiters.com/BHFT", ""},
		{"smartrecruiters board with a locale only", "smartrecruiters", "https://jobs.smartrecruiters.com/ni/BHFT", ""},
		{"smartrecruiters id under 6 digits is not a posting", "smartrecruiters", "https://jobs.smartrecruiters.com/BHFT/12345-senior-compliance-officer", ""},
		// teamtailor: <host>/jobs/<numeric id>[-<title slug>]
		{"teamtailor posting", "teamtailor", "https://acme.teamtailor.com/jobs/1234567-senior-engineer", "1234567"},
		{"teamtailor application page", "teamtailor", "https://acme.teamtailor.com/jobs/1234567-senior-engineer/apply", "1234567"},
		{"teamtailor application page without a slug", "teamtailor", "https://acme.teamtailor.com/jobs/1234567/apply", "1234567"},
		{"teamtailor posting without a slug", "teamtailor", "https://acme.teamtailor.com/jobs/1234567", "1234567"},
		{"teamtailor id outside /jobs/ is not a posting", "teamtailor", "https://acme.teamtailor.com/pages/1234567", ""},
		{"teamtailor slug-only path", "teamtailor", "https://acme.teamtailor.com/jobs/senior-engineer", ""},
		// the rest
		{"a provider outside the table", "workable", "https://apply.workable.com/acme/j/1234/abc", ""},
		{"an unparsable url", "ashby", "https://jobs.ashbyhq.com/%zz", ""},
		{"no provider", "", "https://jobs.ashbyhq.com/ornn/12345678-1234-1234-1234-123456789abc", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := PostingID(c.source, c.raw); got != c.want {
				t.Errorf("PostingID(%q, %q) = %q, want %q", c.source, c.raw, got, c.want)
			}
		})
	}
}

// A vacancy URL that Recognize resolves must yield the same provider PostingID reads, and the
// id must sit in the adapter's id space: the harvest passes Recognize's provider straight on.
func TestPostingIDAgreesWithRecognize(t *testing.T) {
	raw := "https://jobs.ashbyhq.com/ornn/12345678-1234-1234-1234-123456789abc"
	source, board, _, ok := Recognize(raw)
	if !ok || source != "ashby" || board != "ornn" {
		t.Fatalf("Recognize = (%q, %q, %v)", source, board, ok)
	}
	if got := PostingID(source, raw); got != "12345678-1234-1234-1234-123456789abc" {
		t.Errorf("PostingID = %q", got)
	}
}
