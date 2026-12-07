package skilltag

import (
	"slices"
	"testing"
)

// freehire#4605: every slug in notACompetency must be a canonical, or the set silently
// filters nothing and reads as curated.
func TestNotACompetencyHoldsOnlyCanonicals(t *testing.T) {
	canonicals := Canonicals()
	for slug := range notACompetency {
		if !slices.Contains(canonicals, slug) {
			t.Errorf("notACompetency has %q, which is not a canonical skill", slug)
		}
	}
}

// The issue named these as "not skills". The owner kept them anyway: a compliance role is
// really about its standards, and the observability platforms are ordinary tools people put
// on a CV. A later edit must not quietly widen the set to them.
func TestNotACompetencyKeepsStandardsAndTools(t *testing.T) {
	for _, slug := range []string{"gdpr", "iso-27001", "soc-2", "datadog", "newrelic", "claude", "chatgpt"} {
		if NotACompetency(slug) {
			t.Errorf("NotACompetency(%q) = true, want false", slug)
		}
	}
}
