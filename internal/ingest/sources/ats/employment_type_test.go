package ats

import "testing"

func TestLeverEmploymentType(t *testing.T) {
	// Lever's commitment is per-company free text, so the mapping matches keywords.
	cases := map[string]string{
		"Regular Full-Time":     "full_time",
		"Full-Time Maintenance": "full_time",
		"Full Time":             "full_time",
		"Part-Time":             "part_time",
		"Intern":                "internship",
		"Temporary":             "contract",
		"Contractor":            "contract",
		"Variable Hour":         "", // ambiguous → abstain
		"":                      "",
	}
	for in, want := range cases {
		if got := greenhouseEmploymentType(in); got != want {
			t.Errorf("greenhouseEmploymentType(%q) = %q, want %q", in, got, want)
		}
	}
}
