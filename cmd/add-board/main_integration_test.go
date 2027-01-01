//go:build integration

// Run with: go test -tags=integration ./cmd/add-board/
// Requires Docker (testcontainers spins up a throwaway Postgres with the migrations).
//
// Tests call addBoard/retireBoard directly (not runAdd/runRetire) so the database under
// test is testdb's throwaway container, not whatever DATABASE_URL the environment has —
// runAdd/runRetire's own worker.Bootstrap call is CLI-facing production wiring, out of
// reach of a test that wants a specific, disposable database.
package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/jobhash"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestAddBoardInsertsActive(t *testing.T) {
	pool := testdb.Pool(t)
	repo := boardcatalog.NewQueriesRepository(db.New(pool))
	in := boardcatalog.InsertInput{Provider: "greenhouse", Board: "acme", Company: "Acme"}

	if code := addBoard(context.Background(), pool, in, sources.Taxonomy()); code != 0 {
		t.Fatalf("addBoard exit = %d, want 0", code)
	}

	rows, err := repo.ListActiveForProvider(context.Background(), "greenhouse")
	if err != nil {
		t.Fatalf("ListActiveForProvider: %v", err)
	}
	if len(rows) != 1 || rows[0].Status != boardcatalog.StatusActive || rows[0].ActivatedAt == nil {
		t.Fatalf("rows = %+v, want one active row with ActivatedAt set", rows)
	}
}

// Re-adding the same identity is refused, not a second row — the same
// boards_identity_key that guards a crowdsourced duplicate.
func TestAddBoardIsANoOpOnReRun(t *testing.T) {
	pool := testdb.Pool(t)
	repo := boardcatalog.NewQueriesRepository(db.New(pool))
	in := boardcatalog.InsertInput{Provider: "lever", Board: "acme", Company: "Acme"}

	if code := addBoard(context.Background(), pool, in, sources.Taxonomy()); code != 0 {
		t.Fatalf("first addBoard exit = %d, want 0", code)
	}
	if code := addBoard(context.Background(), pool, in, sources.Taxonomy()); code == 0 {
		t.Fatal("second addBoard (duplicate) exit = 0, want nonzero")
	}

	rows, err := repo.ListActiveForProvider(context.Background(), "lever")
	if err != nil {
		t.Fatalf("ListActiveForProvider: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want still exactly 1 (no duplicate)", rows)
	}
}

// runAdd itself refuses an invalid candidate (unknown provider) before ever opening a
// database connection — proven by exercising the real CLI-facing runAdd, which would
// otherwise fail on the environment's DATABASE_URL rather than reach this check.
func TestRunAddRejectsUnknownProviderBeforeTouchingTheDatabase(t *testing.T) {
	if code := runAdd("no-such-provider", "acme", "", "Acme", false, "", true); code == 0 {
		t.Fatal("runAdd with unknown provider exit = 0, want nonzero")
	}
}

func TestRetireBoardRetiresWithoutDeleting(t *testing.T) {
	pool := testdb.Pool(t)
	repo := boardcatalog.NewQueriesRepository(db.New(pool))
	in := boardcatalog.InsertInput{Provider: "gem", Board: "acme", Company: "Acme"}
	if code := addBoard(context.Background(), pool, in, sources.Taxonomy()); code != 0 {
		t.Fatalf("seed addBoard: exit = %d", code)
	}

	if code := retireBoard(context.Background(), pool, "gem", "acme", ""); code != 0 {
		t.Fatalf("retireBoard exit = %d, want 0", code)
	}

	rows, err := repo.ListActiveForProvider(context.Background(), "gem")
	if err != nil {
		t.Fatalf("ListActiveForProvider: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %+v, want none live after retirement", rows)
	}

	var status string
	if err := pool.QueryRow(context.Background(),
		`SELECT status FROM boards WHERE provider = 'gem' AND board = 'acme'`).Scan(&status); err != nil {
		t.Fatalf("row should still exist (retired, not deleted): %v", err)
	}
	if status != string(boardcatalog.StatusRetired) {
		t.Errorf("status = %q, want %q", status, boardcatalog.StatusRetired)
	}
}

func TestRenameBoardCorrectsThePlaceholder(t *testing.T) {
	pool := testdb.Pool(t)
	repo := boardcatalog.NewQueriesRepository(db.New(pool))
	in := boardcatalog.InsertInput{Provider: "greenhouse", Board: "acme-corp", Company: boardcatalog.PlaceholderCompany("acme-corp")}
	if code := addBoard(context.Background(), pool, in, sources.Taxonomy()); code != 0 {
		t.Fatalf("seed addBoard: exit = %d", code)
	}

	if code := renameBoard(context.Background(), pool, "greenhouse", "acme-corp", "", "Acme Corporation Inc."); code != 0 {
		t.Fatalf("renameBoard exit = %d, want 0", code)
	}

	rows, err := repo.ListActiveForProvider(context.Background(), "greenhouse")
	if err != nil {
		t.Fatalf("ListActiveForProvider: %v", err)
	}
	if len(rows) != 1 || rows[0].Company != "Acme Corporation Inc." {
		t.Fatalf("rows = %+v, want the renamed company", rows)
	}
}

// The board's stored jobs, open and closed, move to the new name with it (a crawl would not
// rewrite an unchanged posting) and another board is left alone. The old name is a real employer
// being corrected, not a placeholder, so its slug must NOT be aliased onto the new one.
func TestRenameBoardMovesStoredJobs(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Pool(t)
	in := boardcatalog.InsertInput{Provider: "greenhouse", Board: "acme-corp", Company: "Texas Instruments"}
	if code := addBoard(ctx, pool, in, sources.Taxonomy()); code != 0 {
		t.Fatalf("seed addBoard: exit = %d", code)
	}
	job := func(ext, company, slug string, closed bool) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, company_slug_folded, closed_at)
VALUES ('greenhouse', $1, 'http://x.test', 'Job', 'job-' || $1, $2, $3, replace($3, '-', ''), CASE WHEN $4::bool THEN now() END)`,
			ext, company, slug, closed); err != nil {
			t.Fatalf("seed job %s: %v", ext, err)
		}
	}
	job("acme-corp:1", "Texas Instruments", "texas-instruments", false)
	job("acme-corp:2", "Texas Instruments", "texas-instruments", true)
	job("other:1", "Texas Instruments", "texas-instruments", false)

	if code := renameBoard(ctx, pool, "greenhouse", "acme-corp", "", "Pella"); code != 0 {
		t.Fatalf("renameBoard exit = %d, want 0", code)
	}

	var moved, left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE company = 'Pella' AND company_slug = 'pella' AND company_slug_folded = 'pella'),
count(*) FILTER (WHERE company = 'Texas Instruments') FROM jobs`).Scan(&moved, &left); err != nil {
		t.Fatal(err)
	}
	if moved != 2 || left != 1 {
		t.Fatalf("moved=%d left=%d, want 2 moved (open+closed) and the other board's job untouched", moved, left)
	}
	var aliases int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM company_slug_aliases WHERE alias_slug = 'texas-instruments'`).Scan(&aliases); err != nil {
		t.Fatal(err)
	}
	if aliases != 0 {
		t.Fatalf("texas-instruments aliased %d time(s); a corrected real employer must keep its own slug", aliases)
	}
}

// One posting on two boards of an employer shows once. The exact duplicate pass compares
// role_fingerprint, and the company page is hashed into that, so a rename computes it again.
func TestRenameBoardJoinsTheSamePostingFromTheOtherBoard(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	for i, b := range []struct{ board, company, slug string }{
		{"careers.acme.test", "careers.acme.test", "careers-acme-test"},
		{"acme.phenompro.test", "Acme", "acme"},
	} {
		in := boardcatalog.InsertInput{Provider: "phenom", Board: b.board, Company: b.company}
		if code := addBoard(ctx, pool, in, sources.Taxonomy()); code != 0 {
			t.Fatalf("seed addBoard %s: exit = %d", b.board, code)
		}
		fingerprint := jobhash.RoleFingerprint(db.UpsertJobParams{CompanySlug: b.slug, Title: "Welder", Description: "Welds pipes"})
		if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, description, public_slug, company, company_slug, company_slug_folded, role_fingerprint)
VALUES ('phenom', $1 || ':7', 'http://x.test', 'Welder', 'Welds pipes', 'job-' || $2::int, $3, $4, replace($4, '-', ''), $5)`,
			b.board, i, b.company, b.slug, fingerprint); err != nil {
			t.Fatal(err)
		}
	}
	if code := renameBoard(ctx, pool, "phenom", "careers.acme.test", "", "Acme"); code != 0 {
		t.Fatalf("renameBoard exit = %d, want 0", code)
	}
	if n, err := db.New(pool).RecomputeRoleDuplicatesForCompanies(ctx, []string{"acme"}); err != nil || n != 1 {
		t.Errorf("the exact pass joined %d postings, %v; want 1, nil", n, err)
	}
}

// A board's address is no employer's name, so its page redirects to the new one. A short board id
// may be somebody's name: an alias "nix" -> "n-ix" would hand Nix's postings to N-iX.
func TestRenameBoardRedirectsOnlyAnAddress(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Pool(t)
	for _, c := range []struct{ provider, board, name, oldSlug, want string }{
		{"catsone", "jobs.acme.test", "Acme", "jobs-acme-test", "acme (board_name)"},
		{"greenhouse", "nix", "N-iX", "nix", ""},
	} {
		in := boardcatalog.InsertInput{Provider: c.provider, Board: c.board, Company: c.board}
		if code := addBoard(ctx, pool, in, sources.Taxonomy()); code != 0 {
			t.Fatalf("seed addBoard %s: exit = %d", c.board, code)
		}
		if code := renameBoard(ctx, pool, c.provider, c.board, "", c.name); code != 0 {
			t.Fatalf("renameBoard %s: exit = %d, want 0", c.board, code)
		}
		var got string
		if err := pool.QueryRow(ctx, `SELECT coalesce(max(canonical_slug || ' (' || reason || ')'), '')
FROM company_slug_aliases WHERE alias_slug = $1`, c.oldSlug).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s renamed to %s: alias of %s = %q, want %q", c.board, c.name, c.oldSlug, got, c.want)
		}
	}
}

// A board name live in two regions shares one external_id namespace, so its postings cannot
// be told apart by region: the rename is refused and nothing moves.
func TestRenameBoardRefusesABoardLiveInAnotherRegion(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Pool(t)
	for _, region := range []string{"", "eu"} {
		in := boardcatalog.InsertInput{Provider: "greenhouse", Board: "acme", Region: region, Company: "Acme"}
		if code := addBoard(ctx, pool, in, sources.Taxonomy()); code != 0 {
			t.Fatalf("seed addBoard region %q: exit = %d", region, code)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, company_slug_folded)
VALUES ('greenhouse', 'acme:1', 'http://x.test', 'Job', 'job-acme-1', 'Acme', 'acme', 'acme')`); err != nil {
		t.Fatalf("seed job: %v", err)
	}

	if code := renameBoard(ctx, pool, "greenhouse", "acme", "", "Other"); code != 1 {
		t.Fatalf("renameBoard exit = %d, want 1", code)
	}
	var company, boardCompany string
	if err := pool.QueryRow(ctx, `SELECT company FROM jobs WHERE external_id = 'acme:1'`).Scan(&company); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT company FROM boards WHERE provider = 'greenhouse' AND board = 'acme' AND region = ''`).Scan(&boardCompany); err != nil {
		t.Fatal(err)
	}
	if company != "Acme" || boardCompany != "Acme" {
		t.Fatalf("job company %q, board company %q; want both left as Acme", company, boardCompany)
	}
}

func TestRenameBoardReportsNotFound(t *testing.T) {
	pool := testdb.Pool(t)

	if code := renameBoard(context.Background(), pool, "greenhouse", "no-such-board", "", "New Name"); code == 0 {
		t.Fatal("renameBoard on a nonexistent board exit = 0, want nonzero")
	}
}

func TestRetireBoardReportsNotFound(t *testing.T) {
	pool := testdb.Pool(t)

	if code := retireBoard(context.Background(), pool, "greenhouse", "no-such-board", ""); code == 0 {
		t.Fatal("retireBoard on a nonexistent board exit = 0, want nonzero")
	}
}
