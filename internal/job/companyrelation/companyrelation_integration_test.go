//go:build integration

package companyrelation

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

func seed(t *testing.T, pool *pgxpool.Pool) (userID int64) {
	t.Helper()
	ctx := context.Background()
	userID = testdb.User(t, pool, "proposer@example.test")
	for _, c := range []struct {
		slug, name string
		jobs       int
	}{
		{"krka", "Krka", 3},
		{"krka-tovarna-zdravil-d-d-novo-mesto", "Krka, tovarna zdravil, d. d., Novo mesto", 2},
		{"novartis", "Novartis", 1},
		{"novartis-slovenija", "Novartis Slovenija", 1},
		{"sandoz", "Sandoz", 1},
	} {
		if _, err := pool.Exec(ctx,
			`INSERT INTO companies (slug, name, job_count) VALUES ($1, $2, $3)`, c.slug, c.name, c.jobs); err != nil {
			t.Fatalf("seed company %s: %v", c.slug, err)
		}
		for i := range c.jobs {
			ext := fmt.Sprintf("%s-%d", c.slug, i)
			if _, err := pool.Exec(ctx,
				`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
				 VALUES ('test', $1, 'https://example.test/'||$1, 'Engineer', $2, $3, $1)`,
				ext, c.name, c.slug); err != nil {
				t.Fatalf("seed job %s: %v", ext, err)
			}
		}
	}
	return userID
}

func TestApproveSameMergesAndMovesTheJobs(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)

	// A closed job moves and is renamed too, but is not queued for search.
	if _, err := pool.Exec(ctx,
		`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug, closed_at)
		 VALUES ('test', 'closed-1', 'https://example.test/c', 'Engineer', 'Krka, tovarna zdravil, d. d., Novo mesto',
		         'krka-tovarna-zdravil-d-d-novo-mesto', 'closed-1', now())`); err != nil {
		t.Fatalf("seed closed job: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE search_outbox`); err != nil {
		t.Fatalf("truncate outbox: %v", err)
	}

	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second identical proposal: err = %v, want ErrDuplicate", err)
	}

	d, err := s.Approve(ctx, p.ID, user)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if d.MovedJobs != 3 {
		t.Errorf("moved %d jobs, want 3", d.MovedJobs)
	}
	// Every moved row takes the canon's display name, and only the two open ones are queued.
	var renamed, queued int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM jobs WHERE company_slug = 'krka' AND company = 'Krka' AND (external_id LIKE 'krka-tovarna%' OR external_id = 'closed-1')`).
		Scan(&renamed); err != nil {
		t.Fatal(err)
	}
	if renamed != 3 {
		t.Errorf("%d moved jobs carry the canon's name, want 3", renamed)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_outbox`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 2 {
		t.Errorf("%d jobs queued for search, want the 2 open ones", queued)
	}

	var canon, folded, reason string
	if err := pool.QueryRow(ctx,
		`SELECT canonical_slug, folded_key, reason FROM company_slug_aliases WHERE alias_slug = 'krka-tovarna-zdravil-d-d-novo-mesto'`).
		Scan(&canon, &folded, &reason); err != nil {
		t.Fatalf("read alias: %v", err)
	}
	// The key is the fold of the NAME the source sends, which is what ingest looks up.
	if canon != "krka" || folded != "krkatovarnazdravil" || reason != "moderator" {
		t.Errorf("alias = (%q, %q, %q), want (krka, krkatovarnazdravil, moderator)", canon, folded, reason)
	}
	var left int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM jobs WHERE company_slug = 'krka-tovarna-zdravil-d-d-novo-mesto'`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d jobs left on the retired slug", left)
	}
	var retiredRow int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM companies WHERE slug = 'krka-tovarna-zdravil-d-d-novo-mesto'`).Scan(&retiredRow); err != nil {
		t.Fatal(err)
	}
	if retiredRow != 0 {
		t.Error("the retired company row is still there, so its page answers 200 instead of the 301")
	}

	// Approving again resumes the move rather than refusing, and a rejection is refused.
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Errorf("re-approve: %v", err)
	}
	if err := s.Reject(ctx, p.ID, user); !errors.Is(err, ErrDecided) {
		t.Errorf("reject after approval: err = %v, want ErrDecided", err)
	}
}

// A canon whose name derives to another slug gives that name to no moved job:
// cmd/backfill-derive re-derives the slug from the stored name and would move the job off the
// canon. Each moved job keeps its own name.
func TestApproveSameKeepsJobNamesWhenTheCanonNameDerivesElsewhere(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)
	if _, err := pool.Exec(ctx, `UPDATE companies SET name = 'Krka Group International' WHERE slug = 'krka'`); err != nil {
		t.Fatalf("rename canon: %v", err)
	}

	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	d, err := s.Approve(ctx, p.ID, user)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	var kept int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM jobs WHERE company_slug = 'krka' AND company = 'Krka, tovarna zdravil, d. d., Novo mesto'`).
		Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if d.MovedJobs != 2 || kept != 2 {
		t.Errorf("moved %d jobs, %d of them on the canon with their own name, want 2 and 2", d.MovedJobs, kept)
	}
}

// A move that resumes after the canon's companies row was deleted (cmd/add-board --rename drops
// a row left without jobs) still moves the jobs left behind. They keep their own names, and the
// reconcile writes the canon's row again.
func TestApproveSameResumesWhenTheCanonRowIsGone(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)

	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
		 VALUES ('test', 'left-1', 'https://example.test/l', 'Engineer', 'Krka, tovarna zdravil, d. d., Novo mesto',
		         'krka-tovarna-zdravil-d-d-novo-mesto', 'left-1')`); err != nil {
		t.Fatalf("seed a job the move left behind: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM companies WHERE slug = 'krka'`); err != nil {
		t.Fatalf("delete canon row: %v", err)
	}

	d, err := s.Approve(ctx, p.ID, user)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	var slug, company string
	if err := pool.QueryRow(ctx, `SELECT company_slug, company FROM jobs WHERE external_id = 'left-1'`).
		Scan(&slug, &company); err != nil {
		t.Fatal(err)
	}
	if d.MovedJobs != 1 || slug != "krka" || company != "Krka, tovarna zdravil, d. d., Novo mesto" {
		t.Errorf("moved %d, left-1 = (%q, %q), want 1 moved onto krka with its own name", d.MovedJobs, slug, company)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM companies WHERE slug = 'krka'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Error("the reconcile did not write the canon's companies row again")
	}
}

// Dropping the alias reverses an approved merge. Approving the old proposal again must then
// refuse, not move and rename the jobs that reached the retiring slug since, and the queue
// stops offering it even though the retiring company has a row again.
func TestApproveSameDoesNotResumeAReversedMerge(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)

	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	// The retiring company has a row again, which the queue reads as an unfinished move.
	if _, err := pool.Exec(ctx,
		`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
		 VALUES ('test', 'new-1', 'https://example.test/n', 'Engineer', 'Krka, tovarna zdravil, d. d., Novo mesto',
		         'krka-tovarna-zdravil-d-d-novo-mesto', 'new-1')`); err != nil {
		t.Fatalf("seed a job on the retiring slug: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO companies (slug, name, job_count) VALUES ('krka-tovarna-zdravil-d-d-novo-mesto', 'Krka, tovarna zdravil, d. d., Novo mesto', 1)`); err != nil {
		t.Fatalf("recreate the retiring company row: %v", err)
	}
	if !inQueue(t, s, p.ID) {
		t.Fatal("while the alias stands, the queue does not offer the unfinished move")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM company_slug_aliases WHERE alias_slug = 'krka-tovarna-zdravil-d-d-novo-mesto'`); err != nil {
		t.Fatalf("drop alias: %v", err)
	}
	if inQueue(t, s, p.ID) {
		t.Error("the queue still offers a resume the reversed merge would refuse")
	}

	if _, err := s.Approve(ctx, p.ID, user); !errors.Is(err, ErrConflict) {
		t.Fatalf("resume after the alias was dropped: err = %v, want ErrConflict", err)
	}
	var slug, company string
	if err := pool.QueryRow(ctx, `SELECT company_slug, company FROM jobs WHERE external_id = 'new-1'`).
		Scan(&slug, &company); err != nil {
		t.Fatal(err)
	}
	if slug != "krka-tovarna-zdravil-d-d-novo-mesto" || company != "Krka, tovarna zdravil, d. d., Novo mesto" {
		t.Errorf("new-1 = (%q, %q), want it left on the retiring slug with its own name", slug, company)
	}
}

func TestSameRefusesARetiringCanon(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	if _, err := pool.Exec(ctx,
		`INSERT INTO company_slug_aliases (alias_slug, canonical_slug, folded_key, reason)
		 VALUES ('sandoz-ag', 'sandoz', 'sandozag', 'legal_form')`); err != nil {
		t.Fatal(err)
	}
	_, err := New(pool).Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "sandoz", TargetSlug: "novartis"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict: sandoz is a canon, and retiring it strands its aliases", err)
	}
}

// A canon whose own spelling the registry already files under another company would be a chain
// too: a moved job that takes its name would be re-derived onto that company.
func TestSameRefusesACanonWhoseNameResolvesElsewhere(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	if _, err := pool.Exec(ctx,
		`INSERT INTO company_slug_aliases (alias_slug, canonical_slug, folded_key, reason)
		 VALUES ('kr-ka', 'novartis', 'krka', 'spelling')`); err != nil {
		t.Fatal(err)
	}
	_, err := New(pool).Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict: krka's own spelling resolves to novartis", err)
	}
}

// The redirect of a renamed board is no decision about a name, so it stands in the way of no merge:
// neither on the retiring slug, which the approval takes over, nor on the canon.
func TestApproveSameTakesOverABoardIDsRedirect(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	if _, err := pool.Exec(ctx,
		`INSERT INTO company_slug_aliases (alias_slug, canonical_slug, folded_key, reason)
		 VALUES ('novartis-slovenija', 'lek', 'novartisslovenija', 'board_name'),
		        ('novartis', 'lek', 'novartis', 'board_name')`); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "novartis-slovenija", TargetSlug: "novartis"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	var canon, reason string
	if err := pool.QueryRow(ctx,
		`SELECT canonical_slug, reason FROM company_slug_aliases WHERE alias_slug = 'novartis-slovenija'`).Scan(&canon, &reason); err != nil {
		t.Fatal(err)
	}
	if canon != "novartis" || reason != "moderator" {
		t.Errorf("alias = (%q, %q), want (novartis, moderator)", canon, reason)
	}
}

func TestSubsidiaryLinksAndStaysOneLevel(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)

	p, err := s.Propose(ctx, user, Proposal{Kind: KindSubsidiary, CompanySlug: "novartis-slovenija", TargetSlug: "novartis", Note: "local entity"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	d, err := s.Approve(ctx, p.ID, user)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if d.MovedJobs != 0 {
		t.Errorf("a subsidiary moved %d jobs, want 0", d.MovedJobs)
	}
	var parent string
	if err := pool.QueryRow(ctx,
		`SELECT parent_slug FROM company_parents WHERE child_slug = 'novartis-slovenija'`).Scan(&parent); err != nil {
		t.Fatalf("read link: %v", err)
	}
	if parent != "novartis" {
		t.Errorf("parent = %q, want novartis", parent)
	}

	// novartis-slovenija is now a subsidiary, so nothing may sit under it.
	if _, err := s.Propose(ctx, user, Proposal{Kind: KindSubsidiary, CompanySlug: "sandoz", TargetSlug: "novartis-slovenija"}); !errors.Is(err, ErrConflict) {
		t.Errorf("subsidiary of a subsidiary: err = %v, want ErrConflict", err)
	}
	// novartis has a subsidiary, so it cannot become one.
	if _, err := s.Propose(ctx, user, Proposal{Kind: KindSubsidiary, CompanySlug: "novartis", TargetSlug: "sandoz"}); !errors.Is(err, ErrConflict) {
		t.Errorf("parent becoming a subsidiary: err = %v, want ErrConflict", err)
	}
}

func TestMergeCarriesSubsidiariesToTheCanon(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)
	if _, err := pool.Exec(ctx,
		`INSERT INTO company_parents (child_slug, parent_slug) VALUES ('novartis-slovenija', 'sandoz')`); err != nil {
		t.Fatal(err)
	}
	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "sandoz", TargetSlug: "novartis"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	var parent string
	if err := pool.QueryRow(ctx,
		`SELECT parent_slug FROM company_parents WHERE child_slug = 'novartis-slovenija'`).Scan(&parent); err != nil {
		t.Fatalf("read link: %v", err)
	}
	if parent != "novartis" {
		t.Errorf("parent = %q, want novartis: a merge keeps the retiring slug's subsidiaries", parent)
	}
}

func TestProposeRefusesUnknownCompanyAndBadKind(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)
	if _, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka", TargetSlug: "nobody"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown target: err = %v, want ErrNotFound", err)
	}
	if _, err := s.Propose(ctx, user, Proposal{Kind: "merge", CompanySlug: "krka", TargetSlug: "sandoz"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad kind: err = %v, want ErrInvalid", err)
	}
}

// A canon that is itself a subsidiary takes the retiring slug's subsidiaries up to its own
// parent, so the merge never makes a two-level chain.
func TestMergeIntoASubsidiaryKeepsOneLevel(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)
	if _, err := pool.Exec(ctx,
		`INSERT INTO company_parents (child_slug, parent_slug) VALUES
		   ('novartis-slovenija', 'sandoz'), ('krka', 'novartis')`); err != nil {
		t.Fatal(err)
	}
	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "sandoz", TargetSlug: "krka"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	var parent string
	if err := pool.QueryRow(ctx,
		`SELECT parent_slug FROM company_parents WHERE child_slug = 'novartis-slovenija'`).Scan(&parent); err != nil {
		t.Fatalf("read link: %v", err)
	}
	if parent != "novartis" {
		t.Errorf("parent = %q, want novartis (krka's own parent), not a chain through krka", parent)
	}
}

// The folded key comes from the spelling the postings carry, not from a display name.
func TestMergeKeysTheAliasByThePostingsSpelling(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	if _, err := pool.Exec(ctx,
		`UPDATE companies SET name = 'Krka Pharma' WHERE slug = 'krka-tovarna-zdravil-d-d-novo-mesto'`); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	var folded string
	if err := pool.QueryRow(ctx,
		`SELECT folded_key FROM company_slug_aliases WHERE alias_slug = 'krka-tovarna-zdravil-d-d-novo-mesto'`).Scan(&folded); err != nil {
		t.Fatal(err)
	}
	if folded != "krkatovarnazdravil" {
		t.Errorf("folded_key = %q, want krkatovarnazdravil, the fold of the postings' own spelling", folded)
	}
}

// A merge whose move stopped part-way stays in the queue, so it can be resumed.
func TestUnfinishedMergeStaysInTheQueue(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	s := New(pool)
	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "krka-tovarna-zdravil-d-d-novo-mesto", TargetSlug: "krka"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if rows, err := s.Pending(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("finished merge: pending = %v, %v; want empty", rows, err)
	}
	// What a move killed before its reconcile leaves: the retired slug's row still there.
	if _, err := pool.Exec(ctx,
		`INSERT INTO companies (slug, name) VALUES ('krka-tovarna-zdravil-d-d-novo-mesto', 'x')`); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Pending(ctx)
	if err != nil || len(rows) != 1 || rows[0].Status != "approved" {
		t.Fatalf("pending = %+v, %v; want the approved merge listed for resuming", rows, err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if rows, _ := s.Pending(ctx); len(rows) != 0 {
		t.Errorf("after resume: pending = %+v, want empty", rows)
	}
}

// Merging a parent into one of its own subsidiaries keeps the other subsidiaries, now under
// the surviving one, rather than deleting their links with the retiring parent's.
func TestMergeParentIntoItsSubsidiaryKeepsTheSiblings(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := seed(t, pool)
	if _, err := pool.Exec(ctx,
		`INSERT INTO company_parents (child_slug, parent_slug) VALUES
		   ('novartis', 'sandoz'), ('novartis-slovenija', 'sandoz')`); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	p, err := s.Propose(ctx, user, Proposal{Kind: KindSame, CompanySlug: "sandoz", TargetSlug: "novartis"})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := s.Approve(ctx, p.ID, user); err != nil {
		t.Fatalf("approve: %v", err)
	}
	var parent string
	if err := pool.QueryRow(ctx,
		`SELECT parent_slug FROM company_parents WHERE child_slug = 'novartis-slovenija'`).Scan(&parent); err != nil {
		t.Fatalf("sibling link lost: %v", err)
	}
	if parent != "novartis" {
		t.Errorf("parent = %q, want novartis", parent)
	}
	var selfLinks int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM company_parents WHERE child_slug = 'novartis' OR parent_slug = 'sandoz'`).Scan(&selfLinks); err != nil {
		t.Fatal(err)
	}
	if selfLinks != 0 {
		t.Errorf("%d links still name the retired slug or point the canon at it", selfLinks)
	}
}

// inQueue reports whether the moderator queue lists proposal id.
func inQueue(t *testing.T, s *Service, id int64) bool {
	t.Helper()
	rows, err := s.Pending(context.Background())
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	for _, r := range rows {
		if r.ID == id {
			return true
		}
	}
	return false
}
