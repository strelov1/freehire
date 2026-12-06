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
