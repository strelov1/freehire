package rederive

import (
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
)

// Every board nobody has named yet shows the same label, and each must keep a company page of its own.
func TestRowKeepsUnnamedBoardsApart(t *testing.T) {
	const label, board = "Employer via Paycor", "8A7883d08145828d018187aec7032b16"
	canon := map[string]string{"8a7883c694d8dc700194f130890f032d": "acme"}
	for name, tc := range map[string]struct {
		source, externalID, company string
		want                        string
	}{
		"the board's id is the company": {"paycor", board + ":1", label, "8a7883d08145828d018187aec7032b16"},
		"a merged board stays merged":   {"paycor", "8a7883c694d8dc700194f130890f032d:1", label, "acme"},
		"a name found since wins":       {"paycor", board + ":1", "Globex", "globex"},
		"another source's words":        {"manual", board + ":1", label, "employer-via-paycor"},
	} {
		params, _, _ := Row(db.Job{ID: 1, Source: tc.source, ExternalID: tc.externalID, Title: "Cook", Company: tc.company}, canon)
		if params.CompanySlug != tc.want {
			t.Errorf("%s: CompanySlug = %q, want %q", name, params.CompanySlug, tc.want)
		}
	}
}
