//go:build integration

// Integration tests for the display name a registry read carries, and for the two re-key
// statements: a moderator's approval renames and queues, a merge wave does neither.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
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
		{"mixed-key", "acme", "mixedkey", "spelling"}, // a retired slug that shares the key
	} {
		if _, err := q.InsertCompanySlugAlias(ctx, InsertCompanySlugAliasParams{
			AliasSlug: a.alias, CanonicalSlug: a.canon, FoldedKey: a.key, Reason: a.reason,
		}); err != nil {
			t.Fatalf("seed %s: %v", a.alias, err)
		}
	}
	rows, err := q.ResolveCompanySlugAliases(ctx, []string{"acmewrong", "dollartree", "ghostwrong", "mixedkey", "mixed-key"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got := map[string]ResolveCompanySlugAliasesRow{}
	for _, r := range rows {
		if _, seen := got[r.Slug]; !seen { // the adapter keeps the first row per slug
			got[r.Slug] = r
		}
	}
	for slug, want := range map[string]string{"acmewrong": "Acme", "dollartree": "", "ghostwrong": "", "mixedkey": "Acme", "mixed-key": ""} {
		if r, ok := got[slug]; !ok || r.DisplayName != want {
			t.Errorf("%s: display_name = %q (found %v), want %q", slug, r.DisplayName, ok, want)
		}
	}
}

// A retired slug answers for itself, and any other slug is looked up by its fold. A worker that reads
// the whole list and looks a slug up in it (normalize.MergedInto) must get the same answers.
func TestRegistryAnswersForTheRetiredSlugFirst(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "TRUNCATE company_slug_aliases, companies, jobs RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	for _, a := range []struct{ alias, canon, key, reason string }{
		{"e2m-solutions-private", "e2m-solutions", "e2msolutions", "legal_form"},
		{"dollartree", "dollar-tree", "dollartree", "spelling"},
		{"pep-co", "pep", "pep", "legal_form"},
		{"foo-bar", "the-foo-bar", "thefoobar", "spelling"},
		{"foobar-ltd", "foobar-holding", "foobar", "legal_form"},
		{"nix", "nixos", "nixosfoundation", "spelling"},
		{"acme-labs", "acme-labs-peru", "acmelabs", "board_name"},
		{"acmelabs-ltd", "acmelabs-holding", "acmelabs", "legal_form"},
	} {
		if _, err := q.InsertCompanySlugAlias(ctx, InsertCompanySlugAliasParams{
			AliasSlug: a.alias, CanonicalSlug: a.canon, FoldedKey: a.key, Reason: a.reason,
		}); err != nil {
			t.Fatalf("seed %s: %v", a.alias, err)
		}
	}
	want := map[string]string{
		"e2m-solutions-private": "e2m-solutions", // the name keeps "Private", so only the slug finds it
		"e2-m-solutions":        "e2m-solutions",
		"dollar-tree":           "dollar-tree",
		"pep-co":                "pep",
		"pepco":                 "",            // another company: it shares only the fold of the retired slug
		"foo-bar":               "the-foo-bar", // and not also foobar-holding, which only shares the fold
		"fo-obar":               "foobar-holding",
		"foobar":                "foobar-holding",
		"n-ix":                  "", // a one-word retired slug must not take a company that folds alike
		"nix":                   "",
		"acme-labs":             "acmelabs-holding", // a board's id answers for no name, so the key decides
		"unknown":               "",
	}
	var asked []string
	for slug := range want {
		asked = append(asked, slug)
	}
	rows, err := q.ResolveCompanySlugAliases(ctx, asked)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	resolved := map[string]string{}
	for _, r := range rows {
		if resolved[r.Slug] != "" {
			t.Errorf("%q resolves to %q and %q, want one answer", r.Slug, resolved[r.Slug], r.CanonicalSlug)
		}
		resolved[r.Slug] = r.CanonicalSlug
	}
	list, err := q.ListCompanySlugAliases(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	registry := map[string]string{}
	for _, r := range list {
		if registry[r.Spelling] != "" {
			t.Errorf("the list names %q twice", r.Spelling)
		}
		registry[r.Spelling] = r.CanonicalSlug
	}
	for slug, canon := range want {
		if resolved[slug] != canon {
			t.Errorf("a crawl resolves %q to %q, want %q", slug, resolved[slug], canon)
		}
		got, ok := registry[slug]
		if !ok {
			got = registry[strings.ReplaceAll(slug, "-", "")]
		}
		if got != canon {
			t.Errorf("a worker resolves %q to %q, want %q", slug, got, canon)
		}
	}
}

// A board id's row redirects the old page and answers for no company: neither for a crawl, nor for a
// backfill, nor for an employer who claims the name. A merge by name takes it over.
func TestBoardNameRowOnlyRedirects(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "TRUNCATE company_slug_aliases, companies, jobs RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	record := func(canon, key, reason string) {
		t.Helper()
		if _, err := q.InsertCompanySlugAlias(ctx, InsertCompanySlugAliasParams{
			AliasSlug: "globex", CanonicalSlug: canon, FoldedKey: key, Reason: reason,
		}); err != nil {
			t.Fatalf("record globex -> %s: %v", canon, err)
		}
	}
	// check asks as each reader does. merged is "" while no company was merged into another.
	check := func(when, redirect, merged string) {
		t.Helper()
		var want []string
		if merged != "" {
			want = []string{merged}
		}
		if got, err := q.GetCompanySlugRedirect(ctx, "globex"); err != nil || got != redirect {
			t.Errorf("%s: the old page redirects to %q, %v; want %q", when, got, err, redirect)
		}
		got, err := q.GetCompanySlugAlias(ctx, "globex")
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("%s: alias: %v", when, err)
		}
		if got != merged {
			t.Errorf("%s: globex is merged into %q, want %q", when, got, merged)
		}
		resolved, err := q.ResolveCompanySlugAliases(ctx, []string{"globex", "globexintl"})
		if err != nil {
			t.Fatalf("%s: resolve: %v", when, err)
		}
		var canons []string
		for _, r := range resolved {
			canons = append(canons, r.CanonicalSlug)
		}
		if canons = slices.Compact(canons); !slices.Equal(canons, want) {
			t.Errorf("%s: a crawl resolves the name to %v, want %v", when, canons, want)
		}
		listed, err := q.ListCompanySlugAliases(ctx)
		if err != nil {
			t.Fatalf("%s: list: %v", when, err)
		}
		canons = nil
		for _, r := range listed {
			canons = append(canons, r.CanonicalSlug)
		}
		if canons = slices.Compact(canons); !slices.Equal(canons, want) {
			t.Errorf("%s: a backfill reads %v, want %v", when, canons, want)
		}
	}
	record("globex-peru", "globex", "board_name")
	check("after the rename", "globex-peru", "")
	record("globex-chile", "globex", "board_name")
	check("after a second rename", "globex-peru", "")
	// The key of a merge is the fold of the name the source sends, here "Globex Intl".
	record("globex-group", "globexintl", "spelling")
	check("after the merge", "globex-group", "globex-group")
	if rows, err := q.ResolveCompanySlugAliases(ctx, []string{"globexintl"}); err != nil || len(rows) == 0 {
		t.Errorf("the merge's own key resolves to %+v, %v; want globex-group", rows, err)
	}
	record("globex-holding", "globexintl", "spelling")
	check("the canon is frozen", "globex-group", "globex-group")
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
	moved, err := q.RekeyCompanySlugChunk(ctx, RekeyCompanySlugChunkParams{
		CanonicalSlug: "other", AliasSlug: "other-wrong", ChunkSize: 10,
	})
	if err != nil || len(moved) != 1 {
		t.Fatalf("rekey: moved %v, err=%v", moved, err)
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
