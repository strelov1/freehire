//go:build integration

// Integration test for InsertDerivedCompanySlugAliases: the redirects cmd/backfill-derive
// records, and the registry invariants the statement holds on its own.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"testing"
)

func TestInsertDerivedCompanySlugAliasesGuards(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "TRUNCATE company_slug_aliases, companies, jobs RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	seed := func(alias, canonical, key, reason string) {
		t.Helper()
		if _, err := q.InsertCompanySlugAlias(ctx, InsertCompanySlugAliasParams{
			AliasSlug: alias, CanonicalSlug: canonical, FoldedKey: key, Reason: reason,
		}); err != nil {
			t.Fatalf("seed %s: %v", alias, err)
		}
	}
	seed("frozen-old", "frozen", "frozen", "spelling")    // "frozen" is a canon
	seed("retired", "elsewhere", "elsewhere", "spelling") // "retired" is itself retired
	seed("k-old", "k-canon", "kkey", "spelling")          // key kkey belongs to k-canon
	seed("taken", "first", "taken", "spelling")           // already retired once
	seed("globex", "globex-peru", "globex", "board_name") // a board id decided no name
	seed("board-id", "initech-peru", "boardid", "board_name")

	for _, slug := range []string{"acme", "frozen-new", "retired", "k-new", "second", "mid", "end", "busy", "globex", "initech"} {
		insertCompany(t, pool, slug, slug)
	}
	// An old slug a pass did not empty: some row the pass never saw still carries it.
	if _, err := pool.Exec(ctx,
		`INSERT INTO jobs (source, external_id, url, title, public_slug, company_slug, company)
		 VALUES ('test', 'busy-1', 'http://example.test', 'A job', 'job-busy-1', 'busy-pvt', 'Busy Pvt Ltd')`); err != nil {
		t.Fatalf("seed busy job: %v", err)
	}
	n, err := q.InsertDerivedCompanySlugAliases(ctx, InsertDerivedCompanySlugAliasesParams{
		AliasSlugs:     []string{"acme-pvt", "frozen", "chain-old", "k-other", "taken", "start", "mid", "rowless-old", "busy-pvt", "globex-pvt", "board-id"},
		CanonicalSlugs: []string{"acme", "frozen-new", "retired", "k-new", "second", "mid", "end", "rowless", "busy", "globex", "initech"},
		FoldedKeys:     []string{"acme", "frozen", "chain", "kkey", "taken", "start", "mid", "rowless", "busy", "globex", "initech"},
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if n != 3 {
		t.Errorf("wrote %d, want only acme-pvt, globex-pvt and board-id", n)
	}
	for alias, want := range map[string]string{
		"acme-pvt":    "acme",
		"frozen":      "",      // a canon never moves
		"chain-old":   "",      // no redirect to a retired slug
		"k-other":     "",      // kkey already names k-canon
		"taken":       "first", // the canon froze at first merge
		"start":       "",      // a chain inside the batch: start -> mid -> end
		"mid":         "",
		"rowless-old": "", // the canon has no companies row: the 301 would land on a 404
		"busy-pvt":    "", // still carries a job the pass may never have seen
		"globex-pvt":  "globex",
		"board-id":    "initech",
	} {
		var got string
		err := pool.QueryRow(ctx, `SELECT canonical_slug FROM company_slug_aliases WHERE alias_slug = $1 AND reason <> 'board_name'`, alias).Scan(&got)
		if err != nil && want != "" {
			t.Errorf("%s: %v", alias, err)
		}
		if got != want {
			t.Errorf("%s -> %q, want %q", alias, got, want)
		}
	}
	var reason string
	if err := pool.QueryRow(ctx, `SELECT reason FROM company_slug_aliases WHERE alias_slug = 'acme-pvt'`).Scan(&reason); err != nil || reason != "legal_form" {
		t.Errorf("reason = %q, %v; want legal_form", reason, err)
	}
}
