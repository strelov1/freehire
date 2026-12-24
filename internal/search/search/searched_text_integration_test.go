//go:build integration

package search

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
)

// The engine must match the skill names a document gains (withSkillNames), whatever the
// punctuation and spelling, on their own and beside another word.
func TestSearchFindsTaggedSkillsPastTheCutOnRealEngine(t *testing.T) {
	ctx := context.Background()
	c := startMeili(t)
	if err := c.EnsureIndex(ctx); err != nil {
		t.Fatalf("EnsureIndex: %v", err)
	}
	filler := "We hire an engineer. " + strings.Repeat("alpha beta ", 400)
	jobs := []db.Job{
		{ID: 41, Title: "Platform role", Company: "Acme", PublicSlug: "tagged-41", Description: filler, Skills: []string{"kubernetes", "nodejs", "powerbi"}},
		{ID: 42, Title: "Office role", Company: "Beta", PublicSlug: "untagged-42", Description: filler},
	}
	if err := c.IndexJobs(ctx, toDocs(t, jobs)); err != nil {
		t.Fatalf("IndexJobs: %v", err)
	}
	for _, q := range []string{"kubernetes", "k8s", "Node.js", "nodejs", "power bi", "kubernetes engineer"} {
		res, err := c.Search(ctx, SearchParams{Query: q, Limit: 10})
		if err != nil {
			t.Fatalf("Search(%q): %v", q, err)
		}
		if res.Total != 1 || len(res.Hits) != 1 || res.Hits[0].ID != 41 {
			t.Errorf("%q: total %d, hits %+v, want only the tagged posting", q, res.Total, res.Hits)
		}
	}
}
