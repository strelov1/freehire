//go:build integration

package db

import (
	"context"
	"slices"
	"testing"
)

// The two arrays are one list of pairs. A fingerprint two companies share is counted for each
// apart, and a pair that crosses the ones asked for is not answered.
func TestRoleClusterCountsForReadsPairs(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	post := func(company, externalID, fingerprint string) {
		t.Helper()
		p := withFingerprint(externalID, "Backend Engineer", fingerprint)
		p.CompanySlug = company
		mustUpsert(t, q, p)
	}
	post("acme", "a-1", "fp-shared")
	post("acme", "a-2", "fp-shared")
	post("acme", "a-3", "fp-shared")
	post("acme", "a-4", "fp-other")
	post("globex", "g-1", "fp-shared")
	if _, err := pool.Exec(ctx, "UPDATE jobs SET closed_at = now() WHERE external_id = 'a-3'"); err != nil {
		t.Fatal(err)
	}

	got, err := q.RoleClusterCountsFor(ctx, RoleClusterCountsForParams{
		CompanySlugs:     []string{"acme", "globex", "globex", "initech"},
		RoleFingerprints: []string{"fp-shared", "fp-shared", "fp-other", "fp-shared"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []RoleClusterCountsForRow{
		{CompanySlug: "acme", RoleFingerprint: "fp-shared", RepostCount: 3, MassCount: 2},
		{CompanySlug: "globex", RoleFingerprint: "fp-shared", RepostCount: 1, MassCount: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("counts = %+v\nwant %+v", got, want)
	}
}
