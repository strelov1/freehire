//go:build integration

package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/ingest/rederive"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// insertDerived stores a posting whose derived columns are already right.
func insertDerived(t *testing.T, pool *pgxpool.Pool, name string) int64 {
	t.Helper()
	q := db.New(pool)
	var id int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, description)
		VALUES ('greenhouse', $1, 'https://example.test/' || $1, 'Accountant', $1, 'Acme', 'acme', 'Accountant vacancy')
		RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	j, err := q.GetJob(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	p, _, _ := rederive.Row(j, nil)
	if err := q.UpdateJobDerived(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBackfillSearchOutbox(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	q := db.New(pool)
	exec := func(sql string, args ...any) { t.Helper(); testdb.Exec(t, pool, sql, args...) }
	check := func(want int, sql string, args ...any) {
		t.Helper()
		if got := testdb.Count(t, pool, sql, args...); got != want {
			t.Fatalf("%s: got %d, want %d", sql, got, want)
		}
	}
	insert := func(name string) int64 { t.Helper(); return insertDerived(t, pool, name) }
	owner, visible, closed, private, duplicate := insert("owner"), insert("visible"), insert("closed"), insert("private"), insert("duplicate")
	exec("UPDATE jobs SET closed_at=now(),closed_reason='unseen' WHERE id=$1", closed)
	exec("UPDATE jobs SET is_private=true WHERE id=$1", private)
	exec("UPDATE jobs SET duplicate_of_role=$1, cities=ARRAY['stale'] WHERE id=$2", owner, duplicate)
	exec("UPDATE jobs SET skills=ARRAY['stale'] WHERE id=ANY($1)", []int64{visible, closed, private})
	exec("TRUNCATE search_outbox, search_delete_outbox")

	// A completion from a wave predating this change must leave the new work queued.
	if err := q.EnqueueSearchOutbox(ctx, visible); err != nil {
		t.Fatal(err)
	}
	claims, err := q.ClaimSearchOutboxBatch(ctx, db.ClaimSearchOutboxBatchParams{LeaseSeconds: 600, BatchSize: 10})
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %v, %v", claims, err)
	}
	claim := claims[0]
	before, err := q.GetJob(ctx, visible)
	if err != nil {
		t.Fatal(err)
	}
	win := scanWindow{fromID: owner, maxRows: 5}
	if err := win.configureSearch("1", pool); err != nil {
		t.Fatal(err)
	}
	pass, err := backfillPass(ctx, q, 1, win)
	if err != nil || pass.Updated != 4 || pass.ResumeID != 0 {
		t.Fatalf("changed pass %+v: %v", pass, err)
	}
	check(0, "SELECT count(*) FROM jobs WHERE skills=ARRAY['stale'] OR cities=ARRAY['stale']")
	kept, err := q.CompleteSearchOutbox(ctx, db.CompleteSearchOutboxParams{
		Ids: []int64{claim.ID}, JobIds: []int64{visible},
		ClaimedAt: []pgtype.Timestamptz{claim.ClaimedAt}, JobsUpdatedAt: []pgtype.Timestamptz{before.UpdatedAt},
	})
	if err != nil || kept != 1 {
		t.Fatalf("old completion kept %d: %v", kept, err)
	}
	// The duplicate's cities belong on its owner. What search does not show queues nothing.
	check(2, "SELECT count(*) FROM search_outbox")
	check(2, "SELECT count(*) FROM search_outbox WHERE job_id=ANY($1) AND claimed_at IS NULL", []int64{visible, owner})
	check(0, "SELECT count(*) FROM search_delete_outbox")

	exec("TRUNCATE search_outbox")
	pass, err = backfillPass(ctx, q, 1, win)
	if err != nil || pass.Updated != 0 {
		t.Fatalf("unchanged pass %+v: %v", pass, err)
	}
	check(0, "SELECT count(*) FROM search_outbox")

	// Failure after UpdateJobDerived rolls it back. The same row must still be due on resume.
	exec("UPDATE jobs SET skills=ARRAY['stale'] WHERE id=$1", visible)
	exec("ALTER TABLE search_outbox ADD CONSTRAINT reject_queue CHECK (false)")
	pass, err = backfillPass(ctx, q, 1, win)
	if err == nil || !strings.Contains(err.Error(), "reject_queue") || pass.ResumeID != visible || pass.Updated != 0 {
		t.Fatalf("queue failure %+v: %v", pass, err)
	}
	check(1, "SELECT count(*) FROM jobs WHERE id=$1 AND skills=ARRAY['stale']", visible)
	exec("ALTER TABLE search_outbox DROP CONSTRAINT reject_queue")
}

// Other writers leave the fingerprint or the slug behind without any dictionary change. Such a
// row must neither stop the pass nor be moved by it.
func TestBackfillSearchKeepsTheCluster(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	first, moved, onlyMoved, unset := insertDerived(t, pool, "first"), insertDerived(t, pool, "moved"), insertDerived(t, pool, "only-moved"), insertDerived(t, pool, "unset")
	testdb.Exec(t, pool, "UPDATE jobs SET company_slug='elsewhere', role_fingerprint='old' WHERE id=ANY($1)", []int64{moved, onlyMoved})
	testdb.Exec(t, pool, "UPDATE jobs SET role_fingerprint=NULL WHERE id=$1", unset)
	testdb.Exec(t, pool, "UPDATE jobs SET skills=ARRAY['stale'] WHERE id=ANY($1)", []int64{moved, unset})
	testdb.Exec(t, pool, "TRUNCATE search_outbox")

	pass, err := backfillPass(ctx, db.New(pool), 1, scanWindow{fromID: first, maxRows: 10, search: pool})
	if err != nil || pass.Updated != 2 || pass.ResumeID != 0 || pass.SlugsMoved != 0 || len(pass.MovedTo) != 0 {
		t.Fatalf("pass %+v: %v", pass, err)
	}
	for sql, want := range map[string]int{
		"SELECT count(*) FROM jobs WHERE company_slug='elsewhere' AND role_fingerprint='old'": 2,
		"SELECT count(*) FROM jobs WHERE role_fingerprint IS NULL":                            1,
		"SELECT count(*) FROM jobs WHERE skills=ARRAY['stale']":                               0,
	} {
		if got := testdb.Count(t, pool, sql); got != want {
			t.Errorf("%s: got %d, want %d", sql, got, want)
		}
	}
	if got := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE job_id=ANY($1)", []int64{moved, unset}); got != 2 {
		t.Errorf("queued %d of the two changed postings", got)
	}
	if got := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox"); got != 2 {
		t.Errorf("queued %d postings, want 2", got)
	}
}

// The scan reads ahead of the workers, so a crawl or a delete can come between.
func TestUpdateAndQueueReadsTheRowAgain(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	id := insertDerived(t, pool, "crawled")
	testdb.Exec(t, pool, "UPDATE jobs SET skills=ARRAY['stale'] WHERE id=$1", id)
	testdb.Exec(t, pool, "TRUNCATE search_outbox")

	crawl, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = crawl.Rollback(ctx) }()
	if _, err := crawl.Exec(ctx, "UPDATE jobs SET description='We write PostgreSQL and TypeScript' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	type result struct {
		updated bool
		err     error
	}
	done := make(chan result, 1)
	go func() {
		updated, err := updateAndQueue(ctx, pool, id)
		done <- result{updated, err}
	}()
	for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if testdb.Count(t, pool, "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'") == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the update did not wait for the crawl")
		}
	}
	if err := crawl.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-done; got.err != nil || !got.updated {
		t.Fatalf("after the crawl: %+v", got)
	}
	j, err := db.New(pool).GetJob(ctx, id)
	if err != nil || !slices.Contains(j.Skills, "postgresql") {
		t.Fatalf("skills %v do not come from the crawled text: %v", j.Skills, err)
	}

	testdb.Exec(t, pool, "TRUNCATE search_outbox")
	testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now(), closed_reason='employer_deleted' WHERE id=$1", id)
	testdb.Exec(t, pool, "TRUNCATE search_outbox, search_delete_outbox")
	if updated, err := updateAndQueue(ctx, pool, id); updated || err != nil {
		t.Fatalf("a deleted posting: updated=%v err=%v", updated, err)
	}
	if n := testdb.Count(t, pool, "SELECT (SELECT count(*) FROM search_outbox) + (SELECT count(*) FROM search_delete_outbox)"); n != 0 {
		t.Errorf("a deleted posting queued %d entries", n)
	}
}

// A crawl that inserts into job_activity holds KEY SHARE on the posting and then wants more. The
// update must not wait for it, or the two would block each other.
func TestUpdateAndQueuePassesAKeyShareHolder(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	id := insertDerived(t, pool, "referenced")
	testdb.Exec(t, pool, "UPDATE jobs SET skills=ARRAY['stale'] WHERE id=$1", id)

	child, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Rollback(ctx) }()
	if _, err := child.Exec(ctx, "SELECT 1 FROM jobs WHERE id=$1 FOR KEY SHARE", id); err != nil {
		t.Fatal(err)
	}
	if updated, err := updateAndQueue(ctx, pool, id); !updated || err != nil {
		t.Fatalf("updated=%v err=%v", updated, err)
	}
}
