//go:build integration

package db

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// The per-insert fuzzy check reads a company's open unclaimed (id, title) pairs for every inserted
// row and gives up on a company with more than its cap. Reading those titles from the jobs heap only
// to throw them away was ~44% of the rows this statement read for the busiest inserting companies on
// prod (2026-12-19). This test pins that, on an all-visible heap, an over-cap company is answered from
// jobs_open_fuzzy_candidate_idx alone: no row comes back and no jobs heap row is read. It asserts
// rows, never time, and sets no planner setting.
const (
	fuzzyPlanCompanies = 300
	fuzzyPlanRowsEach  = 10
	fuzzyPlanMaxRows   = 41 // a cap of 40, asked as cap+1 like jobdedup.CanonicalForFuzzy does
)

func TestFuzzyCandidatesCappedSkipsTheHeapForAnOverCapCompany(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	// Filler companies f<n> make the partial index worth using; "big" is over the cap, "small" under it.
	if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, description)
		SELECT 'greenhouse', c || ':' || r, 'https://example.test/' || c || '/' || r, 'Engineer ' || r,
		       'slug-' || c || '-' || r, c, c, 'Body'
		FROM (SELECT 'f' || n AS c, $2::int AS rows FROM generate_series(1, $1) n
		      UNION ALL SELECT 'big', $3 UNION ALL SELECT 'small', $4) co,
		     LATERAL generate_series(1, co.rows) r`,
		fuzzyPlanCompanies, fuzzyPlanRowsEach, fuzzyPlanMaxRows+20, fuzzyPlanMaxRows-1); err != nil {
		t.Fatalf("load: %v", err)
	}
	// What autovacuum keeps true on prod: without an all-visible heap no scan is index-only. See
	// role_recompute_plan_integration_test.go for why CHECKPOINT and INDEX_CLEANUP ON are needed here.
	for _, stmt := range []string{`CHECKPOINT`, `VACUUM (ANALYZE, INDEX_CLEANUP ON) jobs`} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	big, err := q.FuzzyDedupCandidateTitlesForCompanyCapped(ctx, FuzzyDedupCandidateTitlesForCompanyCappedParams{Company: "big", MaxRows: fuzzyPlanMaxRows})
	if err != nil {
		t.Fatalf("big: %v", err)
	}
	if len(big) != 0 {
		t.Errorf("over-cap company returned %d rows, want none", len(big))
	}
	small, err := q.FuzzyDedupCandidateTitlesForCompanyCapped(ctx, FuzzyDedupCandidateTitlesForCompanyCappedParams{Company: "small", MaxRows: fuzzyPlanMaxRows})
	if err != nil {
		t.Fatalf("small: %v", err)
	}
	if len(small) != fuzzyPlanMaxRows-1 {
		t.Errorf("under-cap company returned %d rows, want all %d", len(small), fuzzyPlanMaxRows-1)
	}

	var raw []byte
	if err := pool.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+fuzzyDedupCandidateTitlesForCompanyCapped, "big", int32(fuzzyPlanMaxRows)).Scan(&raw); err != nil {
		t.Fatalf("explain: %v", err)
	}
	var plans []struct {
		Plan planNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 {
		t.Fatalf("decode explain: %v (%d plans) in %s", err, len(plans), raw)
	}
	if read := plans[0].Plan.heapRowsRead("jobs"); read > 0 {
		t.Errorf("read %.0f jobs heap rows for an over-cap company, want 0; plan: %s", read, nodeTypes(plans[0].Plan))
	}
}
