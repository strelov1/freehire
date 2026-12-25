//go:build integration

// Integration test for ListJobsToPing's gate and tiers. The gate mirrors what the search
// index admits and the tier split is a SQL predicate, so only a real Postgres can say
// which rows each tier returns.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"slices"
	"testing"
)

func TestListJobsToPingTiersPartitionTheIndexedCatalogue(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	// id order is creation order; each fixture's shape is set after the upsert so the
	// test states it directly rather than through the pipeline's derivation.
	fixtures := []struct {
		externalID string
		set        string // SQL applied to the row after insert
	}{
		// Another collection's tag leaves a posting in; only talent-networks takes it out.
		{"tech", "is_tech = true, category = 'backend', collections = '{yc}'"},
		{"tech-uncategorised", "is_tech = true, category = ''"},
		{"nurse", "is_tech = false, category = 'healthcare'"},
		{"unknown-tech-signal", "is_tech = NULL, category = 'retail'"},
		{"enrichment-only", `is_tech = false, category = '', enrichment = '{"category":"logistics"}'`},
		// Uncategorized: indexed under "other" (#4412), so eligible in the non-technical tier.
		{"unresolved", "is_tech = false, category = ''"},
		{"enrichment-other", `is_tech = NULL, category = '', enrichment = '{"category":"other"}'`},
		// Excluded from both tiers: what search.DescriptionMissing keeps out of the index.
		{"no-body", "is_tech = false, category = 'retail', description = ''"},
		{"private", "is_tech = true, category = 'backend', is_private = true"},
		{"closed", "is_tech = false, category = 'retail', closed_at = now()"},
		// Excluded from both tiers: a talent network's posting, which the job page marks
		// noindex and the sitemap leaves out.
		{"talent-network", "is_tech = true, category = 'backend', collections = '{yc,talent-networks}'"},
		{"talent-network-non-tech", "is_tech = false, category = 'retail', collections = '{talent-networks}'"},
	}
	ids := map[string]int64{}
	for _, f := range fixtures {
		job, err := ingestUpsert(ctx, q, ingestParams(f.externalID, "Role "+f.externalID))
		if err != nil {
			t.Fatalf("upsert %s: %v", f.externalID, err)
		}
		if _, err := pool.Exec(ctx, "UPDATE jobs SET "+f.set+" WHERE id = $1", job.ID); err != nil {
			t.Fatalf("shape %s: %v", f.externalID, err)
		}
		ids[f.externalID] = job.ID
	}

	tier := func(technical bool) []string {
		t.Helper()
		rows, err := q.ListJobsToPing(ctx, ListJobsToPingParams{Technical: technical, Engine: "google", BatchSize: 100})
		if err != nil {
			t.Fatalf("list technical=%v: %v", technical, err)
		}
		var got []string
		for _, r := range rows {
			for name, id := range ids {
				if id == r.ID {
					got = append(got, name)
				}
			}
		}
		slices.Sort(got)
		return got
	}

	if got, want := tier(true), []string{"tech", "tech-uncategorised"}; !slices.Equal(got, want) {
		t.Errorf("technical tier = %v, want %v", got, want)
	}
	if got, want := tier(false), []string{"enrichment-only", "enrichment-other", "nurse", "unknown-tech-signal", "unresolved"}; !slices.Equal(got, want) {
		t.Errorf("non-technical tier = %v, want %v", got, want)
	}

	// The ledger is per engine and shared by the tiers: a posting announced once is
	// never offered again, whichever tier it was drawn from.
	if err := q.RecordJobSearchPing(ctx, RecordJobSearchPingParams{JobID: ids["nurse"], Engine: "google", Kind: "created"}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if got, want := tier(false), []string{"enrichment-only", "enrichment-other", "unknown-tech-signal", "unresolved"}; !slices.Equal(got, want) {
		t.Errorf("non-technical tier after recording nurse = %v, want %v", got, want)
	}
}

func TestListClosedJobsToPingOffersAnnouncedClosuresNewestFirst(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	fixtures := []struct {
		externalID string
		set        string // SQL applied to the row after insert
		pings      []string
	}{
		{"closed-recently", "closed_at = now() - interval '1 hour'", []string{"created"}},
		{"closed-earlier", "closed_at = now() - interval '2 days'", []string{"created"}},
		// Excluded: never announced, still open, already re-announced, private.
		{"closed-unannounced", "closed_at = now()", nil},
		{"open", "closed_at = NULL", []string{"created"}},
		{"closed-pinged", "closed_at = now()", []string{"created", "closed"}},
		// A private posting is never announced in practice; pinned anyway, so the closed query
		// keeps it out on its own.
		{"closed-private", "closed_at = now(), is_private = true", []string{"created"}},
	}
	ids := map[string]int64{}
	for _, f := range fixtures {
		job, err := ingestUpsert(ctx, q, ingestParams(f.externalID, "Role "+f.externalID))
		if err != nil {
			t.Fatalf("upsert %s: %v", f.externalID, err)
		}
		if _, err := pool.Exec(ctx, "UPDATE jobs SET "+f.set+" WHERE id = $1", job.ID); err != nil {
			t.Fatalf("shape %s: %v", f.externalID, err)
		}
		for _, kind := range f.pings {
			if err := q.RecordJobSearchPing(ctx, RecordJobSearchPingParams{JobID: job.ID, Engine: "indexnow", Kind: kind}); err != nil {
				t.Fatalf("record %s %s: %v", f.externalID, kind, err)
			}
		}
		ids[f.externalID] = job.ID
	}
	// A ping for another engine says nothing about this one.
	if err := q.RecordJobSearchPing(ctx, RecordJobSearchPingParams{JobID: ids["closed-recently"], Engine: "google", Kind: "closed"}); err != nil {
		t.Fatalf("record google: %v", err)
	}

	rows, err := q.ListClosedJobsToPing(ctx, ListClosedJobsToPingParams{Engine: "indexnow", BatchSize: 100})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var got []string
	for _, r := range rows {
		for name, id := range ids {
			if id == r.ID {
				got = append(got, name)
			}
		}
	}
	if want := []string{"closed-recently", "closed-earlier"}; !slices.Equal(got, want) {
		t.Errorf("closed to ping = %v, want %v", got, want)
	}
}
