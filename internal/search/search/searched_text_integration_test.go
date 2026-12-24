//go:build integration

package search

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/dict/skilltag"
	"github.com/strelov1/freehire/internal/platform/db"
)

// The engine must match the names a document gains (withSkillNames): on their own, beside another
// word and by another spelling. And withSkillNames may skip a name whose words the text already
// holds, wherever they stand, only while the engine splits every name as searchWords does
// ("C++", ".NET", "CI/CD").
func TestSearchFindsSkillNamesOnRealEngine(t *testing.T) {
	ctx := context.Background()
	c := startMeili(t)
	if err := c.EnsureIndex(ctx); err != nil {
		t.Fatalf("EnsureIndex: %v", err)
	}
	past := "We hire an engineer. " + strings.Repeat("alpha beta ", 400)
	jobs := []db.Job{
		{ID: 1, Title: "Platform role", CompanySlug: "past-the-cut", PublicSlug: "tagged", Description: past, Skills: []string{"kubernetes", "nodejs", "powerbi"}},
		{ID: 2, Title: "Office role", CompanySlug: "past-the-cut", PublicSlug: "untagged", Description: past},
	}
	type search struct{ query, company string }
	var searches []search
	for _, q := range []string{"kubernetes", "k8s", "Node.js", "nodejs", "power bi", "kubernetes engineer"} {
		searches = append(searches, search{q, "past-the-cut"})
	}
	for _, canonical := range skilltag.Canonicals() {
		for _, name := range skilltag.Spellings(canonical) {
			words := searchWords(name)
			slices.Reverse(words)
			id := int64(len(jobs) + 1)
			company := fmt.Sprintf("scattered-%d", id)
			jobs = append(jobs, db.Job{ID: id, Title: "Role", CompanySlug: company, PublicSlug: company, Description: strings.Join(words, " alpha ")})
			searches = append(searches, search{`"` + name + `"`, company})
		}
	}
	if err := c.IndexJobs(ctx, toDocs(t, jobs)); err != nil {
		t.Fatalf("IndexJobs: %v", err)
	}
	for _, s := range searches {
		res, err := c.Search(ctx, SearchParams{Query: s.query, Filter: fmt.Sprintf("company_slug = %q", s.company), Limit: 10})
		if err != nil {
			t.Fatalf("Search(%q): %v", s.query, err)
		}
		if res.Total != 1 || len(res.Hits) != 1 || res.Hits[0].PublicSlug == "untagged" {
			t.Errorf("%s in %s: total %d, hits %+v, want its one posting", s.query, s.company, res.Total, res.Hits)
		}
	}
}
