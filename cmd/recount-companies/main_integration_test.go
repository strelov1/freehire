//go:build integration

package main

import (
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The whole run against a real Postgres: a setting Postgres does not know would otherwise fail only in production.
func TestRun_CountsOpenJobs(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	t.Setenv("DATABASE_URL", pool.Config().ConnString())
	t.Setenv("ANALYTICS_DATABASE_URL", "")
	if _, err := pool.Exec(ctx, `INSERT INTO companies (slug, name) VALUES ('acme', 'Acme'), ('globex', 'Globex')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO jobs
 (source, external_id, public_slug, url, title, description, company_slug, closed_at)
 VALUES ('lever','a1','a1','https://example.test/a1','Engineer','Build','acme',NULL),
        ('lever','a2','a2','https://example.test/a2','Designer','Draw','acme',NULL),
        ('lever','a3','a3','https://example.test/a3','Manager','Lead','acme',now()),
        ('lever','g1','g1','https://example.test/g1','Engineer','Build','globex',now())`); err != nil {
		t.Fatal(err)
	}
	if code := run(); code != 0 {
		t.Fatalf("run = %d, want 0", code)
	}
	var acme, globex int
	if err := pool.QueryRow(ctx, `SELECT max(job_count) FILTER (WHERE slug = 'acme'), max(job_count) FILTER (WHERE slug = 'globex') FROM companies`).Scan(&acme, &globex); err != nil {
		t.Fatal(err)
	}
	if acme != 2 || globex != 0 {
		t.Errorf("open jobs of acme and globex = (%d, %d), want (2, 0)", acme, globex)
	}
}
