//go:build integration

package migrate_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/migrate"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

const blueGreenVersion = "0360_searchdb_bluegreen.sql"

// Undo only 0360 in this test's private clone so the runner installs the real triggers.
func pendingBlueGreen(t *testing.T) (*pgxpool.Pool, []migrate.Migration) {
	t.Helper()
	pool := bootstrapped(t)
	testdb.Exec(t, pool, `
		DROP FUNCTION searchdb_route_revision, searchdb_capturing, searchdb_mark,
		    searchdb_capture_outbox, searchdb_capture_ack, searchdb_capture_job,
		    searchdb_hide_job, searchdb_guard_claim CASCADE;
		DROP TABLE searchdb_rollout, searchdb_target, searchdb_dirty, searchdb_hidden,
		    searchdb_hidden_total, searchdb_writes, searchdb_visibility;
		DROP SEQUENCE searchdb_revision, searchdb_fence_seq;`)
	sql, err := os.ReadFile(filepath.Join(repoRoot(t), "migrations", blueGreenVersion))
	if err != nil {
		t.Fatal(err)
	}
	return pool, []migrate.Migration{{Version: blueGreenVersion, SQL: string(sql)}}
}

// RefreshUnchangedJob can lock the outbox even on a miss. UpsertJob then needs
// jobs in the same transaction. On the original runner the DDL already owns jobs
// when it queues behind this writer, so the second statement closes the cycle.
func TestBlueGreenMigrationLetsIngestFinish(t *testing.T) {
	pool, files := pendingBlueGreen(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	writer, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Rollback(context.Background()) }()
	if _, err := writer.Exec(ctx, "UPDATE search_outbox SET attempts=0 WHERE false"); err != nil {
		t.Fatal(err)
	}

	done := runBlueGreen(ctx, pool, files)
	waitForMigration(t, ctx, pool, done, `SELECT EXISTS (
		SELECT FROM pg_stat_activity WHERE datname = current_database()
		AND $1 = ANY(pg_blocking_pids(pid)))`, writer.Conn().PgConn().PID())
	if _, err := writer.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug)
		VALUES ('test','order','https://example.test/job','Engineer','order')`); err != nil {
		t.Fatal(err)
	}
	if err := writer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := testdb.Count(t, pool, "SELECT count(*) FROM jobs WHERE external_id='order'"); n != 1 {
		t.Fatalf("committed jobs = %d", n)
	}
	if !recorded(t, pool, blueGreenVersion) || testdb.Count(t, pool, "SELECT count(*) FROM searchdb_rollout") != 0 {
		t.Fatal("expected 0360 recorded with rollout disabled")
	}
	if _, applied, err := migrate.NewRunner(pool).Run(ctx, files, false); err != nil || len(applied) != 0 {
		t.Fatalf("rerun applied %v, error %v", applied, err)
	}
}

// A writer can also start with jobs and enqueue later. The first attempt
// must give the queue back to this writer before retrying the migration.
func TestBlueGreenMigrationYieldsToJobWriter(t *testing.T) {
	pool, files := pendingBlueGreen(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	writer, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Rollback(context.Background()) }()
	if _, err := writer.Exec(ctx, "LOCK TABLE jobs IN ROW EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}

	done := runBlueGreen(ctx, pool, files)
	waitForMigration(t, ctx, pool, done, migrationBackingOff)
	if _, err := writer.Exec(ctx, "LOCK TABLE search_outbox IN ROW EXCLUSIVE MODE NOWAIT"); err != nil {
		t.Fatalf("outbox held during backoff: %v", err)
	}
	if err := writer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestBlueGreenMigrationCancelWhileOutboxBusy(t *testing.T) {
	pool, files := pendingBlueGreen(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	writer, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Rollback(context.Background()) }()
	if _, err := writer.Exec(ctx, "LOCK TABLE search_outbox IN ROW EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := runBlueGreen(runCtx, pool, files)
	waitForMigration(t, ctx, pool, done, migrationBackingOff)
	stop()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("wanted cancellation, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not interrupt its backoff")
	}
	if recorded(t, pool, blueGreenVersion) || testdb.Count(t, pool,
		"SELECT count(*) FROM pg_class WHERE oid=to_regclass('public.searchdb_rollout')") != 0 {
		t.Fatal("canceled migration left a version or schema behind")
	}
}

// The runner keeps the session advisory lock between transactions. An idle
// holder has rolled back and is waiting outside the transaction.
const migrationBackingOff = `SELECT EXISTS (
	SELECT FROM pg_stat_activity a JOIN pg_locks l USING (pid)
	WHERE a.datname=current_database() AND l.locktype='advisory' AND l.granted
	AND a.state='idle' AND a.xact_start IS NULL AND a.query ILIKE 'rollback%')`

func runBlueGreen(ctx context.Context, pool *pgxpool.Pool, files []migrate.Migration) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, applied, err := migrate.NewRunner(pool).Run(ctx, files, false)
		if err == nil && !slices.Equal(applied, []string{blueGreenVersion}) {
			err = fmt.Errorf("applied %v", applied)
		}
		done <- err
	}()
	return done
}

func waitForMigration(t *testing.T, ctx context.Context, pool *pgxpool.Pool, done <-chan error, query string, args ...any) {
	t.Helper()
	for {
		var ready bool
		if err := pool.QueryRow(ctx, query, args...).Scan(&ready); err != nil {
			t.Fatal(err)
		}
		// Waiting for jobs after taking the queue would stall a job-first
		// writer even if a short lock_timeout eventually broke the cycle.
		if testdb.Count(t, pool, `SELECT count(*) FROM pg_locks
			WHERE database = (SELECT oid FROM pg_database WHERE datname=current_database())
			AND relation='jobs'::regclass AND mode='ShareRowExclusiveLock' AND NOT granted`) != 0 {
			t.Fatal("migration queued for jobs while holding the outbox")
		}
		if ready {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("migration finished before writer: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
}
