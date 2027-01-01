package linkimport

import (
	"testing"

	"github.com/strelov1/freehire/internal/ingest/linksource"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

// A link or native-discovery import follows the crawl's rule: the platform's level does not decide
// an executive grade.
func TestDraftReadsExecutivesFromTheTitle(t *testing.T) {
	for _, c := range []struct{ title, stated, want string }{
		{"Director of Engineering", "lead", ""},
		{"Backend Engineer", "c_level", ""},
		{"Backend Engineer", "senior", "senior"},
	} {
		d := draftFrom(linksource.Resolved{Source: "smartrecruiters", Job: sources.Job{Title: c.title, Seniority: c.stated}})
		if got := d.Seniority; got != c.want {
			t.Errorf("%q stated as %q: Seniority = %q, want %q", c.title, c.stated, got, c.want)
		}
	}
}
