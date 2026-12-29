//go:build integration

package rollout

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestInactiveRolloutLeavesQueuesAlone(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	if _, err := Load(ctx, pool); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("before init: %v", err)
	}
	testdb.Exec(t, pool, "INSERT INTO search_delete_outbox (job_id) VALUES (123)")
	testdb.Exec(t, pool, "UPDATE search_delete_outbox SET claimed_at=now() WHERE job_id=123")
	if n := testdb.Count(t, pool, "SELECT count(*) FROM searchdb_dirty"); n != 0 {
		t.Fatalf("unexpected capture: %d marks", n)
	}
	testdb.Exec(t, pool, "INSERT INTO searchdb_rollout(writer,epoch) VALUES ('a',1)")
	state, err := Load(ctx, pool)
	if err != nil || state.Active() || state.Writer != "a" {
		t.Fatalf("initial state %+v: %v", state, err)
	}
	testdb.Exec(t, pool, "UPDATE searchdb_rollout SET candidate='b', phase='preparing'")
	if _, err := pool.Exec(ctx, "UPDATE search_delete_outbox SET claimed_at=clock_timestamp() WHERE job_id=123"); err == nil {
		t.Fatal("an unassigned consumer claimed the writer's delete")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	current, err := LoadForUpdate(ctx, tx)
	if err != nil || !current.Active() || current.Revision <= state.Revision || current.Candidate != "b" {
		t.Fatalf("prepared state %+v: %v", current, err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL freehire.searchdb_release = 'a'"); err != nil {
		t.Fatal(err)
	}
	tag, err := tx.Exec(ctx, "UPDATE search_delete_outbox SET claimed_at=clock_timestamp() WHERE job_id=123")
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("writer's claim: %v, %v", tag, err)
	}
}

func TestStandbyRevisionAndOrphanRemoval(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	testdb.Exec(t, pool, "INSERT INTO searchdb_target(release, capture) VALUES ('a', true), ('b',true), ('retired',false)")
	targets, err := Targets(ctx, pool)
	if err != nil || len(targets) != 3 || !targets["b"].Capture || targets["retired"].Capture {
		t.Fatalf("targets: %+v, %v", targets, err)
	}
	// The job was deleted from the source without a queue entry. A later
	// generic refresh cannot undo the pending removal.
	for _, hidden := range []bool{true, false} {
		if err := Mark(ctx, pool, []int64{55, 55}, hidden, "a"); err != nil {
			t.Fatal(err)
		}
	}
	var target string
	var first, last int64
	var removal bool
	if err := pool.QueryRow(ctx, `SELECT target, first_revision, revision, removal FROM searchdb_dirty WHERE job_id=55`).Scan(&target, &first, &last, &removal); err != nil {
		t.Fatal(err)
	}
	if target != "b" || !removal || first >= last || testdb.Count(t, pool, "SELECT count(*) FROM searchdb_dirty") != 1 {
		t.Fatalf("unexpected pending changes: target=%s removal=%v revisions=%d..%d", target, removal, first, last)
	}
	for range 2 {
		if err := QueueOrphans(ctx, pool, "b"); err != nil {
			t.Fatal(err)
		}
	}
	if n := testdb.Count(t, pool, "SELECT count(*) FROM search_delete_outbox WHERE job_id=55"); n != 1 {
		t.Fatalf("queued %d removals", n)
	}
}

func TestHandoffExcludesConcurrentWrites(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := LockWrites(ctx, tx); err != nil {
		t.Fatal(err)
	}
	var acquired bool
	const try = "SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))"
	if err := pool.QueryRow(ctx, try, WriteLock).Scan(&acquired); err != nil || acquired {
		t.Fatalf("handoff admitted during a write: %v, %v", acquired, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	owner, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Rollback(ctx) }()
	if err := ExcludeWrites(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock_shared(hashtextextended($1,0))", WriteLock).Scan(&acquired); err != nil || acquired {
		t.Fatalf("write admitted during handoff: %v, %v", acquired, err)
	}
	first, err := StandbyToken(ctx, owner, 7)
	if err != nil {
		t.Fatal(err)
	}
	next, err := StandbyToken(ctx, owner, 7)
	if err != nil || first <= EpochToken(7) || first >= next || next >= WriterToken(8, 1) {
		t.Fatalf("invalid delivery order %d, %d: %v", first, next, err)
	}
}

// Hold the first mark between drawing its revision and reaching the row.
// A later removal commits first, across the follower's boundary.
func TestMarkOutOfOrderRetainsBoundary(t *testing.T) {
	pool := testdb.Pool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	testdb.Exec(t, pool, "INSERT INTO searchdb_target (release,capture) VALUES ('b',true)")
	testdb.Exec(t, pool, `CREATE FUNCTION pause_mark() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock(123);
			RETURN NEW;
		END $$`)
	testdb.Exec(t, pool, `CREATE TRIGGER pause BEFORE INSERT ON searchdb_dirty
		FOR EACH ROW WHEN (NOT NEW.removal) EXECUTE FUNCTION pause_mark()`)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(123)"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Mark(ctx, pool, []int64{99}, false, "") }()
	for {
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks
			WHERE locktype='advisory' AND NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("mark finished before the boundary: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	var boundary, delivered int64
	if err := tx.QueryRow(ctx, "SELECT pg_sequence_last_value('searchdb_revision')").Scan(&boundary); err != nil {
		t.Fatal(err)
	}
	if err := Mark(ctx, tx, []int64{99}, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, "SELECT revision FROM searchdb_dirty WHERE job_id=99").Scan(&delivered); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var first, revision int64
	var removal bool
	if err := pool.QueryRow(ctx, `SELECT first_revision, revision, removal FROM searchdb_dirty
		WHERE target='b' AND job_id=99`).Scan(&first, &revision, &removal); err != nil {
		t.Fatal(err)
	}
	// The earlier mark still blocks attestation. A stale delivery must
	// not be able to clear it by matching the intervening revision.
	if first != boundary || revision <= delivered || !removal {
		t.Fatalf("boundary %d, delivered %d, pending %d..%d, removal %v", boundary, delivered, first, revision, removal)
	}
}
