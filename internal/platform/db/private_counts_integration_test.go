//go:build integration

package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// markPrivate turns a seeded public fixture row into a private pasted JD, matching
// internal/job/privatejob's source and visibility.
func markPrivate(t *testing.T, pool *pgxpool.Pool, externalID string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"UPDATE jobs SET is_private = true, source = 'pasted' WHERE external_id = $1", externalID); err != nil {
		t.Fatalf("mark %s private: %v", externalID, err)
	}
}

func postJob(t *testing.T, q *Queries, externalID, company, fingerprint string) {
	t.Helper()
	p := withFingerprint(externalID, "Staff Engineer", fingerprint)
	p.CompanySlug = company
	mustUpsert(t, q, p)
}

// A private pasted JD shares company_slug and role_fingerprint with public postings.
// One user's private JD must not inflate the repost/mass counts served for a public job.
func TestPrivateRoleClusterCountExcludesPrivateJobs(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	postJob(t, q, "acme:public", "acme", "fp-repro-private")
	postJob(t, q, "acme:private", "acme", "fp-repro-private")
	markPrivate(t, pool, "acme:private")

	c, err := q.RoleClusterCount(ctx, RoleClusterCountParams{
		CompanySlug:     "acme",
		RoleFingerprint: pgtype.Text{String: "fp-repro-private", Valid: true},
	})
	if err != nil {
		t.Fatalf("RoleClusterCount: %v", err)
	}
	if c.RepostCount != 1 || c.MassCount != 1 {
		t.Errorf("RoleClusterCount = repost %d mass %d, want 1/1 (private posting must not count)", c.RepostCount, c.MassCount)
	}
}

// The bulk lookup reindex builds for public postings must not count private postings:
// a cluster of one public and one private row is not a cluster, while two public rows still are.
func TestPrivateRoleClusterCountsAllExcludesPrivateJobs(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	postJob(t, q, "acme:public", "acme", "fp-private-solo")
	postJob(t, q, "acme:private", "acme", "fp-private-solo")
	markPrivate(t, pool, "acme:private")
	postJob(t, q, "acme:pair-1", "acme", "fp-public-pair")
	postJob(t, q, "acme:pair-2", "acme", "fp-public-pair")

	rows, err := q.RoleClusterCountsAll(ctx)
	if err != nil {
		t.Fatalf("RoleClusterCountsAll: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("clusters = %d, want 1 (only the public pair): %+v", len(rows), rows)
	}
	if rows[0].RoleFingerprint.String != "fp-public-pair" || rows[0].RepostCount != 2 || rows[0].MassCount != 2 {
		t.Errorf("cluster = %+v, want fp-public-pair repost 2 mass 2", rows[0])
	}
}

// The per-pair count used for live search documents and cards must not count private rows.
func TestPrivateRoleClusterCountsForExcludesPrivateJobs(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	postJob(t, q, "acme:public", "acme", "fp-repro-private")
	postJob(t, q, "acme:private", "acme", "fp-repro-private")
	markPrivate(t, pool, "acme:private")

	rows, err := q.RoleClusterCountsFor(ctx, RoleClusterCountsForParams{
		CompanySlugs:     []string{"acme"},
		RoleFingerprints: []string{"fp-repro-private"},
	})
	if err != nil {
		t.Fatalf("RoleClusterCountsFor: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1: %+v", len(rows), rows)
	}
	if rows[0].RepostCount != 1 || rows[0].MassCount != 1 {
		t.Errorf("counts = %+v, want repost 1 mass 1 (private posting must not count)", rows[0])
	}
}

// Link intake asks whether a company is already carried. A private pasted JD is invisible
// to everyone else and must not answer yes; a public posting for the company still does.
func TestPrivateCompanyHasOtherJobsExcludesPrivateJobs(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()

	t.Run("only private row is not coverage", func(t *testing.T) {
		truncate(t, pool)
		postJob(t, q, "acme:private", "acme", "fp-private-only")
		markPrivate(t, pool, "acme:private")

		carried, err := q.CompanyHasOtherJobs(ctx, CompanyHasOtherJobsParams{
			CompanySlug: "acme",
			Source:      "weblink",
			ExternalID:  "incoming",
		})
		if err != nil {
			t.Fatalf("CompanyHasOtherJobs: %v", err)
		}
		if carried {
			t.Errorf("CompanyHasOtherJobs = true, want false: a private pasted JD is not catalogue coverage")
		}
	})

	t.Run("public row is coverage", func(t *testing.T) {
		truncate(t, pool)
		postJob(t, q, "acme:private", "acme", "fp-private-only")
		markPrivate(t, pool, "acme:private")
		postJob(t, q, "acme:public", "acme", "fp-public")

		carried, err := q.CompanyHasOtherJobs(ctx, CompanyHasOtherJobsParams{
			CompanySlug: "acme",
			Source:      "weblink",
			ExternalID:  "incoming",
		})
		if err != nil {
			t.Fatalf("CompanyHasOtherJobs: %v", err)
		}
		if !carried {
			t.Errorf("CompanyHasOtherJobs = false, want true: the company has a public posting")
		}
	})
}
