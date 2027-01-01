//go:build integration

package main

import (
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// Both catalogue lookups against a real Postgres, each under the setting run() gives it: a name
// Postgres does not know would fail the rebuild only after it had started.
func TestLookups_AnswerUnderTheirSettings(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	// One role posted three times: a2 is folded into a1 and a3 has closed. b1 stands alone.
	if _, err := pool.Exec(ctx, `INSERT INTO jobs
 (source, external_id, public_slug, url, title, description, company_slug, role_fingerprint, countries, closed_at)
 VALUES ('lever','a1','a1','https://example.test/a1','Engineer','Build','acme','role-a','{de}',NULL),
        ('lever','a2','a2','https://example.test/a2','Engineer','Build','acme','role-a','{pl}',NULL),
        ('lever','a3','a3','https://example.test/a3','Engineer','Build','acme','role-a','{fr}',now()),
        ('lever','b1','b1','https://example.test/b1','Designer','Draw','acme','role-b','{es}',NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE jobs SET duplicate_of_role = (SELECT id FROM jobs WHERE external_id = 'a1') WHERE external_id = 'a2'`); err != nil {
		t.Fatal(err)
	}
	var a1, b1 int64
	if err := pool.QueryRow(ctx, `SELECT max(id) FILTER (WHERE external_id = 'a1'), max(id) FILTER (WHERE external_id = 'b1') FROM jobs`).Scan(&a1, &b1); err != nil {
		t.Fatal(err)
	}

	reality, err := worker.WithLocal(ctx, pool, readInHeapOrder, buildRealityLookup)
	if err != nil {
		t.Fatalf("reality lookup: %v", err)
	}
	if repost, mass := reality("acme", "role-a"); repost != 3 || mass != 2 {
		t.Errorf("role-a counts = (%d, %d), want (3, 2)", repost, mass)
	}
	if repost, mass := reality("acme", "role-b"); repost != 1 || mass != 1 {
		t.Errorf("a role posted once counts = (%d, %d), want (1, 1)", repost, mass)
	}

	geo, err := worker.WithLocal(ctx, pool, sortInMemory, buildClosureGeoLookup)
	if err != nil {
		t.Fatalf("closure geo lookup: %v", err)
	}
	if got, want := geo(a1).Countries, []string{"de", "pl"}; !slices.Equal(got, want) {
		t.Errorf("a1 countries = %v, want %v", got, want)
	}
	if got := geo(b1).Countries; len(got) != 0 {
		t.Errorf("b1 represents nobody, yet its closure adds %v", got)
	}
}
