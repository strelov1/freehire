//go:build integration

// Integration test for the batches of the source-wide close (closeBySource). In one statement the
// first close of a source that leaked for months outlasts the run and rolls back, run after run.
// Run with: go test -tags=integration ./cmd/ingest/
// Requires Docker (testcontainers spins up a throwaway Postgres with the migrations).
package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

const batchedSource = "habr_career"

// beforeQuery calls run before every execution of the named query.
type beforeQuery struct {
	db.DBTX
	name string
	run  func(ctx context.Context)
}

func (b beforeQuery) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "-- name: "+b.name+" ") {
		b.run(ctx)
	}
	return b.DBTX.QueryRow(ctx, sql, args...)
}

// seedStaleSource stores n open postings nothing has listed for three days.
func seedStaleSource(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, description)
		SELECT $1, ':' || g, 'https://example.test/' || g, 'Engineer', 'slug-' || g, 'Acme', 'acme', 'Body'
		FROM generate_series(1, $2::int) g`, batchedSource, n); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE job_activity SET last_seen_at = now() - interval '72 hours'`); err != nil {
		t.Fatal(err)
	}
}

func openJobs(t *testing.T, pool *pgxpool.Pool) (n int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE closed_at IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSweepProvider_ClosesASourceInBatches(t *testing.T) {
	pool := testdb.Pool(t)
	const stale = sourceCloseBatch + 1
	seedStaleSource(t, pool, stale)

	statements := 0
	q := db.New(beforeQuery{DBTX: pool, name: "CloseUnseenJobsBySource", run: func(context.Context) { statements++ }})
	closed, skipped, err := sweepProvider(context.Background(), q, batchedSource, pgconv.Instant(time.Now().Add(-48*time.Hour)), nil, nil, true)
	if err != nil || skipped != 0 || closed != stale {
		t.Errorf("sweepProvider = %d closed, %d skipped, %v; want %d, 0, nil", closed, skipped, err, stale)
	}
	if open := openJobs(t, pool); open != 0 {
		t.Errorf("%d stale postings are still open", open)
	}
	if statements != 3 {
		t.Errorf("closed in %d statements, want 3: a full batch, the rest, and one that finds nothing", statements)
	}
}

// A batch the deadline cuts rolls back and fails the run, so the close ends while there is time
// and reports what it committed.
func TestCloseBySource_StopsBeforeTheRunsTimeCutsABatch(t *testing.T) {
	pool := testdb.Pool(t)
	seedStaleSource(t, pool, 2)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	q := db.New(beforeQuery{DBTX: pool, name: "CloseUnseenJobsBySource", run: func(ctx context.Context) {
		deadline, _ := ctx.Deadline()
		time.Sleep(time.Until(deadline) * 6 / 10)
	}})
	closed, err := closeBySource(ctx, q, db.CloseUnseenJobsBySourceParams{
		Source: batchedSource, Cutoff: pgconv.Instant(time.Now().Add(-48 * time.Hour)), BatchSize: 1,
	})
	if err != nil || closed != 1 {
		t.Errorf("closeBySource = %d closed, %v; want 1, nil", closed, err)
	}
	if open := openJobs(t, pool); open != 1 {
		t.Errorf("%d postings are open, want 1 for the next run", open)
	}
}

// A row Postgres cannot write fails its batch. The fallback then closes what is left around it, and
// the batches committed before it stay counted.
func TestSweepProvider_ClosesAroundAnUnclosableRowInABatch(t *testing.T) {
	pool := testdb.Pool(t)
	const stale = sourceCloseBatch + 3
	seedStaleSource(t, pool, stale)
	var last int64
	if err := pool.QueryRow(context.Background(), `SELECT max(id) FROM jobs`).Scan(&last); err != nil {
		t.Fatal(err)
	}
	blockCloseFor(t, pool, last)

	closed, skipped, err := sweepProvider(context.Background(), db.New(pool), batchedSource, pgconv.Instant(time.Now().Add(-48*time.Hour)), nil, nil, true)
	if err != nil || skipped != 1 || closed != stale-1 {
		t.Errorf("sweepProvider = %d closed, %d skipped, %v; want %d, 1, nil", closed, skipped, err, stale-1)
	}
	if open := openJobs(t, pool); open != 1 {
		t.Errorf("%d postings are open, want only the unclosable one", open)
	}
}

// When the run's time ends, every row left would fail the same way: that is one unfinished close,
// not thousands of unclosable rows.
func TestSweepRowByRow_StopsWhenTheRunsTimeEnds(t *testing.T) {
	pool := testdb.Pool(t)
	seedStaleSource(t, pool, 3)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	q := db.New(beforeQuery{DBTX: pool, name: "CloseUnseenJobByID", run: func(context.Context) {
		if calls++; calls == 2 {
			cancel()
		}
	}})
	closed, skipped, err := sweepRowByRow(ctx, q, batchedSource, pgconv.Instant(time.Now().Add(-48*time.Hour)), nil, nil, true)
	if err == nil || closed != 1 || skipped != 0 || calls != 2 {
		t.Errorf("sweepRowByRow = %d closed, %d skipped, %v after %d rows; want 1, 0 and an error after 2", closed, skipped, err, calls)
	}
}
