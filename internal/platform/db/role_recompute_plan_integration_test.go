//go:build integration

package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/strelov1/freehire/internal/platform/json"
)

// The role-duplicate recompute walks every open row of 500 companies per call. Reading those rows from
// the jobs heap cost ~15 s a call on prod (2026-12-18, almost all of it disk reads), so the statement
// reads them from jobs_open_role_cluster_cover_idx instead and goes to the heap only for a row whose
// marker changes. This test pins that on the plan the generated statement gets: a re-run over companies
// whose markers are already right reads no jobs heap row at all. It fails when a column canon or target
// reads leaves the index's INCLUDE list, or when target stops filtering unchanged rows before the
// UPDATE's primary-key probe. It asserts rows, never time, and sets no planner setting.
const (
	rolePlanCompanies = 400
	rolePlanRowsEach  = 30
	rolePlanRolesEach = 10 // clusters of rolePlanRowsEach / rolePlanRolesEach postings
	rolePlanBatch     = 20
)

// heapRowsRead counts the rows a plan read from relation's heap: an index-only scan reports its heap
// fetches, every other scan of the relation reads each row it returned or filtered. The UPDATE node is
// skipped: the rows it writes were read by the scans under it.
func (n planNode) heapRowsRead(relation string) float64 {
	var total float64
	if n.RelationName == relation {
		switch n.NodeType {
		case "Index Only Scan":
			total += n.HeapFetches
		case "ModifyTable":
		default:
			total += (n.ActualRows + n.FilteredRows + n.RecheckedRows) * n.ActualLoops
		}
	}
	for _, child := range n.Plans {
		total += child.heapRowsRead(relation)
	}
	return total
}

// vacuumJobsAllVisible vacuums jobs until every page of its heap is marked all-visible, as autovacuum
// keeps 97% of them on prod: without the mark no scan is index-only.
//
// The test server commits asynchronously (testdb: synchronous_commit=off), and VACUUM cannot mark a
// page all-visible while a commit on it is not yet flushed, so CHECKPOINT flushes the WAL first.
// INDEX_CLEANUP ON: with few dead rows VACUUM skips index cleanup by default, and a page still holding
// a dead line pointer is never marked either.
//
// One pass is not enough when another session of this database holds a snapshot from before the load:
// VACUUM then marks nothing, and says nothing. Autoanalyze is such a session, and it wakes up for
// exactly the rows a test has just loaded.
func vacuumJobsAllVisible(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	var pages, visible int
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		for _, stmt := range []string{`CHECKPOINT`, `VACUUM (ANALYZE, INDEX_CLEANUP ON) jobs`} {
			if _, err := pool.Exec(ctx, stmt); err != nil {
				t.Fatalf("%s: %v", stmt, err)
			}
		}
		if err := pool.QueryRow(ctx, `SELECT relpages, relallvisible FROM pg_class WHERE oid = 'jobs'::regclass`).Scan(&pages, &visible); err != nil {
			t.Fatalf("read the visibility of jobs: %v", err)
		}
		if visible >= pages {
			return
		}
	}
	t.Fatalf("only %d of %d jobs pages are all-visible after 30 s of VACUUM: another session holds an old snapshot", visible, pages)
}

func TestRecomputeRoleDuplicatesReadsNoHeapRowForAnUnchangedBatch(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	// Company c<n> holds rolePlanRowsEach open postings spread over rolePlanRolesEach roles.
	if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, description, role_fingerprint)
		SELECT 'greenhouse', 'c' || c || ':' || r, 'https://example.test/' || c || '/' || r, 'Engineer ' || (r % $3),
		       'slug-' || c || '-' || r, 'C' || c, 'c' || lpad(c::text, 4, '0'), 'Body', 'fp-' || c || '-' || (r % $3)
		FROM generate_series(1, $1) c, generate_series(1, $2) r`, rolePlanCompanies, rolePlanRowsEach, rolePlanRolesEach); err != nil {
		t.Fatalf("load: %v", err)
	}
	batch := make([]string, 0, rolePlanBatch)
	for c := 1; c <= rolePlanBatch; c++ {
		batch = append(batch, fmt.Sprintf("c%04d", c))
	}
	marked, err := q.RecomputeRoleDuplicatesForCompanies(ctx, batch)
	if err != nil {
		t.Fatalf("first recompute: %v", err)
	}
	wantMarked := int64(rolePlanBatch * (rolePlanRowsEach - rolePlanRolesEach))
	if marked != wantMarked {
		t.Fatalf("first recompute marked %d rows, want %d (every posting of a role but its oldest)", marked, wantMarked)
	}
	vacuumJobsAllVisible(t, pool)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var raw []byte
	if err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+recomputeRoleDuplicatesForCompanies, batch).Scan(&raw); err != nil {
		t.Fatalf("explain: %v", err)
	}
	var plans []struct {
		Plan planNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 {
		t.Fatalf("decode explain: %v (%d plans) in %s", err, len(plans), raw)
	}
	plan := plans[0].Plan
	if read := plan.heapRowsRead("jobs"); read != 0 {
		t.Errorf("a re-run over %d companies whose markers are already right read %.0f jobs heap rows, want 0: "+
			"canon or target reads a column jobs_open_role_cluster_cover_idx does not include, or target no "+
			"longer drops unchanged rows before the UPDATE. Plan: %s", rolePlanBatch, read, nodeTypes(plan))
	}
}
