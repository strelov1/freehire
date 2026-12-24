//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The pass reads the postings to update through the analytics reader and writes through the
// primary. Without a replica configured, as here, the reader is a session on the same database.
func TestPropagate_CopiesThenFindsNothing(t *testing.T) {
	t.Setenv("ANALYTICS_DATABASE_URL", "")
	pool := testdb.Pool(t)
	ctx := context.Background()
	for _, sql := range []string{
		`INSERT INTO companies (slug, name) VALUES ('stripe', 'Stripe')`,
		`INSERT INTO jobs (source, external_id, url, title, public_slug, company_slug)
		 VALUES ('test', '1', 'https://example.test/1', 'Backend Engineer', 'backend-engineer-1', 'stripe')`,
		`UPDATE companies SET collections = '{yc}' WHERE slug = 'stripe'`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	for run, want := range []int64{1, 0} {
		if got, err := propagate(ctx, pool); err != nil || got != want {
			t.Errorf("run %d updated %d jobs (%v), want %d", run+1, got, err, want)
		}
	}
	var tagged bool
	if err := pool.QueryRow(ctx, `SELECT collections = '{yc}' FROM jobs`).Scan(&tagged); err != nil || !tagged {
		t.Errorf("the job carries its company's set: %v (%v)", tagged, err)
	}
}
