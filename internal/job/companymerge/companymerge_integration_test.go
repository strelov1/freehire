//go:build integration

package companymerge

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/job/jobhash"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The company page is hashed into role_fingerprint, so a merge has to compute it again, or the
// exact duplicate pass keeps the same posting from the two pages apart.
func TestRekeyWritesTheRoleFingerprint(t *testing.T) {
	ctx := t.Context()
	print := func(slug string) string {
		return jobhash.RoleFingerprint(db.UpsertJobParams{CompanySlug: slug, Title: "Welder", Description: "Welds pipes"})
	}
	for name, rekey := range map[string]func(*pgxpool.Pool) RekeyFunc{
		"rule-made merge": Rekey,
		"approved merge":  func(pool *pgxpool.Pool) RekeyFunc { return RekeyRenaming(pool, "Acme") },
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			for _, slug := range []string{"acme", "acme-inc"} {
				if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, description, company, company_slug, public_slug, role_fingerprint)
					VALUES ('test', $1, 'https://example.test/' || $1, 'Welder', '<p>Welds pipes</p>', 'Acme', $1, $1, $2)`, slug, print(slug)); err != nil {
					t.Fatal(err)
				}
			}
			// A chunk whose fingerprints are refused moves nothing, so the next run finds its rows.
			if _, err := pool.Exec(ctx, fmt.Sprintf("ALTER TABLE jobs ADD CONSTRAINT refuse CHECK (public_slug = 'acme' OR role_fingerprint = '%s')", print("acme-inc"))); err != nil {
				t.Fatal(err)
			}
			if n, err := MoveJobs(ctx, rekey(pool), "acme-inc", "acme", 500); err == nil || n != 0 {
				t.Fatalf("MoveJobs with the fingerprints refused = %d, %v; want 0 and an error", n, err)
			}
			if _, err := pool.Exec(ctx, "ALTER TABLE jobs DROP CONSTRAINT refuse"); err != nil {
				t.Fatal(err)
			}
			if n, err := MoveJobs(ctx, rekey(pool), "acme-inc", "acme", 500); err != nil || n != 1 {
				t.Fatalf("MoveJobs = %d, %v; want 1, nil", n, err)
			}
			if n, err := db.New(pool).RecomputeRoleDuplicatesForCompanies(ctx, []string{"acme"}); err != nil || n != 1 {
				t.Errorf("the exact pass joined %d postings, %v; want 1, nil", n, err)
			}
		})
	}
}
