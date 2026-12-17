//go:build integration

// Integration tests for the display name a registry read carries, and for the two re-key
// statements: a moderator's approval renames and queues, a merge wave does neither.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"testing"
)

func TestResolveCompanySlugAliasesDisplayNameByReason(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "TRUNCATE company_slug_aliases, companies, jobs, search_outbox RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	insertCompany(t, pool, "acme", "Acme")
	insertCompany(t, pool, "dollar-tree", "Dollar Tree")
	for _, a := range []struct{ alias, canon, key, reason string }{
		{"acme-wrong", "acme", "acmewrong", "moderator"},
		{"dollartree", "dollar-tree", "dollartree", "spelling"},
		{"ghost-wrong", "ghost", "ghostwrong", "moderator"}, // canon has no companies row
		{"mixed-a", "acme", "mixedkey", "legal_form"},       // one key, one canon, two reasons
		{"mixed-b", "acme", "mixedkey", "moderator"},
	} {
		if _, err := q.InsertCompanySlugAlias(ctx, InsertCompanySlugAliasParams{
			AliasSlug: a.alias, CanonicalSlug: a.canon, FoldedKey: a.key, Reason: a.reason,
		}); err != nil {
			t.Fatalf("seed %s: %v", a.alias, err)
		}
	}
	rows, err := q.ResolveCompanySlugAliases(ctx, []string{"acmewrong", "dollartree", "ghostwrong", "mixedkey"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got := map[string]ResolveCompanySlugAliasesRow{}
	for _, r := range rows {
		if _, seen := got[r.FoldedKey]; !seen { // the adapter keeps the first row per key
			got[r.FoldedKey] = r
		}
	}
	for key, want := range map[string]string{"acmewrong": "Acme", "dollartree": "", "ghostwrong": "", "mixedkey": "Acme"} {
		if r, ok := got[key]; !ok || r.DisplayName != want {
			t.Errorf("%s: display_name = %q (found %v), want %q", key, r.DisplayName, ok, want)
		}
	}
}

func TestRekeyRenamesOnlyForAnApproval(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "TRUNCATE company_slug_aliases, companies, jobs, search_outbox RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	for _, id := range []string{"a-1", "a-2", "b-1"} {
		slug := "acme-wrong"
		if id == "b-1" {
			slug = "other-wrong"
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
			 VALUES ('test', $1, 'http://example.test/'||$1, 'Engineer', 'Wrong Name', $2, $1)`, id, slug); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	// A merge wave: slug moves, name stays, nothing queued.
	n, err := q.RekeyCompanySlugChunk(ctx, RekeyCompanySlugChunkParams{
		CanonicalSlug: "other", AliasSlug: "other-wrong", ChunkSize: 10,
	})
	if err != nil || n != 1 {
		t.Fatalf("rekey: n=%d err=%v", n, err)
	}
	var name, folded string
	if err := pool.QueryRow(ctx, `SELECT company, company_slug_folded FROM jobs WHERE external_id = 'b-1'`).Scan(&name, &folded); err != nil {
		t.Fatal(err)
	}
	if name != "Wrong Name" || folded != "other" {
		t.Errorf("merge wave: company=%q folded=%q, want the name untouched", name, folded)
	}
	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_outbox`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 0 {
		t.Errorf("merge wave queued %d jobs for search, want 0", queued)
	}

	// An empty canon name keeps each row's own company.
	if _, err := pool.Exec(ctx,
		`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
		 VALUES ('test', 'c-1', 'http://example.test/c-1', 'Engineer', 'Keep Me', 'keep-wrong', 'c-1')`); err != nil {
		t.Fatal(err)
	}
	if ids, err := q.RekeyAndRenameCompanySlugChunk(ctx, RekeyAndRenameCompanySlugChunkParams{
		CanonicalSlug: "keep", AliasSlug: "keep-wrong", Name: "", ChunkSize: 10,
	}); err != nil || len(ids) != 1 {
		t.Fatalf("empty canon name: moved %v, %v; want the one row", ids, err)
	}
	var slug string
	if err := pool.QueryRow(ctx, `SELECT company, company_slug FROM jobs WHERE external_id = 'c-1'`).Scan(&name, &slug); err != nil || name != "Keep Me" || slug != "keep" {
		t.Errorf("empty canon name: company = %q, slug = %q (err %v), want the company kept and the slug moved", name, slug, err)
	}
	if _, err := pool.Exec(ctx, "TRUNCATE search_outbox"); err != nil {
		t.Fatal(err)
	}

	// An approval: slug and name move, the open public rows are queued. A user's private JD on
	// the same slug moves too but keeps the name its owner gave it, and is not queued.
	if _, err := pool.Exec(ctx,
		`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug, is_private)
		 VALUES ('test', 'p-1', 'http://example.test/p-1', 'Engineer', 'My Own Label', 'acme-wrong', 'p-1', true)`); err != nil {
		t.Fatal(err)
	}
	ids, err := q.RekeyAndRenameCompanySlugChunk(ctx, RekeyAndRenameCompanySlugChunkParams{
		CanonicalSlug: "acme", AliasSlug: "acme-wrong", Name: "Acme", ChunkSize: 10,
	})
	if err != nil || len(ids) != 3 {
		t.Fatalf("rekey+rename: ids=%v err=%v", ids, err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM jobs WHERE company = 'Acme' AND company_slug = 'acme' AND company_slug_folded = 'acme'`).Scan(&queued); err != nil || queued != 2 {
		t.Errorf("renamed rows = %d (err %v), want 2", queued, err)
	}
	if err := pool.QueryRow(ctx, `SELECT company, company_slug FROM jobs WHERE external_id = 'p-1'`).Scan(&name, &slug); err != nil || name != "My Own Label" || slug != "acme" {
		t.Errorf("private JD: company = %q, slug = %q (err %v), want its own name kept and the slug moved", name, slug, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_outbox`).Scan(&queued); err != nil || queued != 2 {
		t.Errorf("queued = %d (err %v), want 2", queued, err)
	}
}
