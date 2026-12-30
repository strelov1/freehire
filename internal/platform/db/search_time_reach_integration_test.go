//go:build integration

// Integration tests for the writes that used to reach the search index only at the next
// full rebuild: a duplicate's change re-queuing its canonical owner (migration 0240), a
// withheld-as-unseen posting re-queued when its source lists it again, the time-crossings
// pass, and the view-count rollup. Reuses startPostgres/truncate and insertChunkTestJob.
package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// searchOutboxCount counts a job's search_outbox rows.
func searchOutboxCount(t *testing.T, pool *pgxpool.Pool, jobID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		"SELECT count(*) FROM search_outbox WHERE job_id = $1", jobID).Scan(&n); err != nil {
		t.Fatalf("count search_outbox for job %d: %v", jobID, err)
	}
	return n
}

func enqueueAgeCrossings(ctx context.Context, q *Queries, since, until pgtype.Timestamptz) (int64, error) {
	var n int64
	for after := int64(0); ; {
		r, err := q.EnqueueSearchAgeCrossings(ctx, EnqueueSearchAgeCrossingsParams{
			OldDays: 90, StaleDays: 15, Since: since, Until: until, AfterID: after, ChunkSize: 1,
		})
		if err != nil {
			return n, err
		}
		n += r.Enqueued
		if r.LastID == 0 {
			return n, nil
		}
		after = r.LastID
	}
}

// enqueueTimeCrossings runs both halves of the time-crossings pass the way cmd/reindex does,
// one row per call so every chunk boundary is crossed.
func enqueueTimeCrossings(t *testing.T, q *Queries, since, until pgtype.Timestamptz) int64 {
	t.Helper()
	ctx := context.Background()
	n, err := enqueueAgeCrossings(ctx, q, since, until)
	if err != nil {
		t.Fatalf("enqueue age crossings: %v", err)
	}
	for after := int64(0); ; {
		r, err := q.EnqueueSearchUnseenCrossings(ctx, EnqueueSearchUnseenCrossingsParams{
			Sources: []string{"test"}, UnseenSeconds: []int64{14 * 24 * 3600},
			Since: since, Until: until, AfterID: after, ChunkSize: 1,
		})
		if err != nil {
			t.Fatalf("enqueue unseen crossings after %d: %v", after, err)
		}
		n += r.Enqueued
		if r.LastID == 0 {
			return n
		}
		after = r.LastID
	}
}

func TestSearchReachWithoutRebuild(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()

	reset := func(t *testing.T) {
		t.Helper()
		truncate(t, pool)
		clearOutbox(t, pool)
	}
	exec := func(t *testing.T, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	ts := func(d time.Duration) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: time.Now().Add(d), Valid: true}
	}

	t.Run("a duplicate's change queues its canonical owner", func(t *testing.T) {
		for _, tc := range []struct {
			name, change string
			want         int
		}{
			{"closes", "UPDATE jobs SET closed_at = now() WHERE id = $1", 1},
			{"geography moves", "UPDATE jobs SET countries = '{DE}' WHERE id = $1", 1},
			{"leaves the cluster", "UPDATE jobs SET duplicate_of_role = NULL WHERE id = $1", 1},
			{"unrelated write", "UPDATE jobs SET title = 'Renamed' WHERE id = $1", 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reset(t)
				owner := insertChunkTestJob(t, pool, "owner", "acme")
				dup := insertChunkTestJob(t, pool, "dup", "acme")
				exec(t, "UPDATE jobs SET duplicate_of_role = $1 WHERE id = $2", owner, dup)
				clearOutbox(t, pool)

				exec(t, tc.change, dup)
				if got := searchOutboxCount(t, pool, owner); got != tc.want {
					t.Errorf("owner queued %d times, want %d", got, tc.want)
				}
			})
		}
	})

	t.Run("a chain queues the canonical root, not the middle", func(t *testing.T) {
		reset(t)
		root := insertChunkTestJob(t, pool, "root", "acme")
		mid := insertChunkTestJob(t, pool, "mid", "acme")
		leaf := insertChunkTestJob(t, pool, "leaf", "acme")
		exec(t, "UPDATE jobs SET duplicate_of_role = $1 WHERE id = $2", root, mid)
		exec(t, "UPDATE jobs SET duplicate_of_role = $1 WHERE id = $2", mid, leaf)
		clearOutbox(t, pool)

		exec(t, "UPDATE jobs SET closed_at = now() WHERE id = $1", leaf)
		if got := searchOutboxCount(t, pool, root); got != 1 {
			t.Errorf("root queued %d times, want 1", got)
		}
		if got := searchOutboxCount(t, pool, mid); got != 0 {
			t.Errorf("non-canonical middle queued %d times, want 0", got)
		}
	})

	t.Run("a posting re-seen after going unseen is queued back", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			lastSeen time.Duration
			want     int
		}{
			{"was withheld", -20 * 24 * time.Hour, 1},
			{"was still shown", -24 * time.Hour, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reset(t)
				id := insertChunkTestJob(t, pool, "seen", "acme")
				exec(t, "UPDATE job_activity SET last_seen_at = $1 WHERE job_id = $2", ts(tc.lastSeen), id)
				clearOutbox(t, pool)

				if _, err := q.TouchJob(ctx, TouchJobParams{
					Source: "test", ExternalID: "seen", WithheldIfSeenBefore: ts(-14 * 24 * time.Hour),
				}); err != nil {
					t.Fatalf("touch: %v", err)
				}
				if got := searchOutboxCount(t, pool, id); got != tc.want {
					t.Errorf("TouchJob queued %d, want %d", got, tc.want)
				}

				// The cheap re-crawl write: same rule. The match key is the row's own state.
				exec(t, "UPDATE jobs SET content_hash = 'h' WHERE id = $1", id)
				exec(t, "UPDATE job_activity SET last_seen_at = $1 WHERE job_id = $2", ts(tc.lastSeen), id)
				clearOutbox(t, pool)
				if _, err := q.RefreshUnchangedJob(ctx, RefreshUnchangedJobParams{
					Source: "test", ExternalID: "seen", ContentHash: pgtype.Text{String: "h", Valid: true},
					WithheldIfSeenBefore: ts(-14 * 24 * time.Hour),
				}); err != nil {
					t.Fatalf("refresh: %v", err)
				}
				if got := searchOutboxCount(t, pool, id); got != tc.want {
					t.Errorf("RefreshUnchangedJob queued %d, want %d", got, tc.want)
				}
			})
		}
	})

	// A re-seen posting whose entry a wave already holds must survive the wave's completion, or the
	// wave that is removing its document leaves nothing behind to restore it.
	t.Run("a re-seen posting survives the completion of a wave holding its entry", func(t *testing.T) {
		reset(t)
		id := insertChunkTestJob(t, pool, "held", "acme")
		exec(t, "UPDATE job_activity SET last_seen_at = $1 WHERE job_id = $2", ts(-20*24*time.Hour), id)
		clearOutbox(t, pool)
		exec(t, "INSERT INTO search_outbox (job_id, job_posted_at, claimed_at) VALUES ($1, now(), now())", id)
		var heldEntry int64
		if err := pool.QueryRow(ctx, "SELECT id FROM search_outbox WHERE job_id = $1", id).Scan(&heldEntry); err != nil {
			t.Fatal(err)
		}

		if _, err := q.TouchJob(ctx, TouchJobParams{
			Source: "test", ExternalID: "held", WithheldIfSeenBefore: ts(-14 * 24 * time.Hour),
		}); err != nil {
			t.Fatalf("touch: %v", err)
		}
		completeSearchEntry(t, q, heldEntry, id)
		if got := searchOutboxCount(t, pool, id); got != 1 {
			t.Errorf("entries left after the wave completed = %d, want 1", got)
		}
	})

	t.Run("the time-crossings pass queues exactly the postings that crossed", func(t *testing.T) {
		reset(t)
		crossedAge := insertChunkTestJob(t, pool, "aged", "acme")
		young := insertChunkTestJob(t, pool, "young", "acme")
		wentUnseen := insertChunkTestJob(t, pool, "unseen", "acme")
		otherSource := insertChunkTestJob(t, pool, "other", "acme")
		// Re-posted long after it was first seen: fake freshness ends 15 days after posted_at.
		repostedFresh := insertChunkTestJob(t, pool, "reposted", "acme")
		// Both its dates turned 15 days old: its class is corrected in the index, and it is too young
		// to carry the fake-freshness flag.
		turnedStale := insertChunkTestJob(t, pool, "turned-stale", "acme")
		exec(t, "UPDATE jobs SET created_at = $1, posted_at = $1 WHERE id = $2", ts(-15*24*time.Hour-time.Hour), turnedStale)
		exec(t, "UPDATE jobs SET created_at = $1 WHERE id = $2", ts(-90*24*time.Hour-time.Hour), crossedAge)
		exec(t, "UPDATE jobs SET created_at = $1 WHERE id = $2", ts(-10*24*time.Hour), young)
		exec(t, "UPDATE jobs SET created_at = $1 WHERE id = $2", ts(-14*24*time.Hour-time.Hour), wentUnseen)
		exec(t, "UPDATE job_activity SET last_seen_at = $1 WHERE job_id = $2", ts(-14*24*time.Hour-time.Hour), wentUnseen)
		exec(t, "UPDATE jobs SET source = 'nowindow', created_at = $1 WHERE id = $2", ts(-14*24*time.Hour-time.Hour), otherSource)
		exec(t, "UPDATE job_activity SET last_seen_at = $1 WHERE job_id = $2", ts(-14*24*time.Hour-time.Hour), otherSource)
		exec(t, "UPDATE jobs SET created_at = $1, posted_at = $2 WHERE id = $3",
			ts(-100*24*time.Hour), ts(-15*24*time.Hour-time.Hour), repostedFresh)
		// Crossed, but not listable: a closed posting on the age half, a repost on the unseen half.
		closedAged := insertChunkTestJob(t, pool, "closed-aged", "acme")
		exec(t, "UPDATE jobs SET created_at = $1, closed_at = now() WHERE id = $2", ts(-90*24*time.Hour-time.Hour), closedAged)
		dupUnseen := insertChunkTestJob(t, pool, "dup-unseen", "acme")
		exec(t, "UPDATE jobs SET duplicate_of_role = $1 WHERE id = $2", wentUnseen, dupUnseen)
		exec(t, "UPDATE job_activity SET last_seen_at = $1 WHERE job_id = $2", ts(-14*24*time.Hour-time.Hour), dupUnseen)
		// An age crossing needs no job_activity row: the unseen half walks that table, the age half does not.
		exec(t, "DELETE FROM job_activity WHERE job_id = $1", crossedAge)
		clearOutbox(t, pool)

		if n := enqueueTimeCrossings(t, q, ts(-2*time.Hour), ts(0)); n != 3 {
			t.Errorf("queued %d postings, want 3", n)
		}
		for id, want := range map[int64]int{
			crossedAge: 1, young: 0, wentUnseen: 1, otherSource: 0, repostedFresh: 1, turnedStale: 0, closedAged: 0, dupUnseen: 0,
		} {
			if got := searchOutboxCount(t, pool, id); got != want {
				t.Errorf("job %d queued %d, want %d", id, got, want)
			}
		}
	})

	t.Run("age chunks resume past conflicts and count each crossing once", func(t *testing.T) {
		reset(t)
		until := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
		since := until.Add(-2 * time.Hour)
		// Jobs 1 and 42 are exactly at the excluded lower bounds. Job 40
		// crosses both thresholds at the inclusive upper bound.
		exec(t, `INSERT INTO jobs (id, source, external_id, url, title, public_slug, created_at, posted_at, is_private)
			OVERRIDING SYSTEM VALUE
			SELECT id, 'test', 'age-' || id, 'https://example.test/' || id, 'Age', 'age-' || id, created, posted, private
			FROM (VALUES
				(1, $1::timestamptz - interval '90 days', NULL::timestamptz, false),
				(40, $2::timestamptz - interval '90 days', $2::timestamptz - interval '15 days', false),
				(42, $2::timestamptz - interval '91 days', $1::timestamptz - interval '15 days', false),
				(95, $2::timestamptz - interval '91 days', $2::timestamptz - interval '15 days', false),
				(99, $2::timestamptz - interval '90 days', NULL, true),
				(9500, $2::timestamptz - interval '90 days 1 hour', NULL, false)
			) AS v(id, created, posted, private)`, since, until)
		clearOutbox(t, pool)

		check := func(after, last, enqueued int64) {
			t.Helper()
			got, err := q.EnqueueSearchAgeCrossings(ctx, EnqueueSearchAgeCrossingsParams{
				OldDays: 90, StaleDays: 15, AfterID: after, ChunkSize: 2,
				Since: pgtype.Timestamptz{Time: since, Valid: true},
				Until: pgtype.Timestamptz{Time: until, Valid: true},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got.LastID != last || got.Enqueued != enqueued {
				t.Fatalf("after %d: got %+v, want last ID %d and %d enqueued", after, got, last, enqueued)
			}
		}
		check(0, 95, 2)
		check(0, 95, 0) // A retry finds every job of the first chunk in the queue.
		check(95, 9500, 1)
		check(9500, 0, 0)
		for id, want := range map[int64]int{1: 0, 40: 1, 42: 0, 95: 1, 99: 0, 9500: 1} {
			if got := searchOutboxCount(t, pool, id); got != want {
				t.Errorf("job %d queued %d times, want %d", id, got, want)
			}
		}
	})

	t.Run("sparse age chunks avoid scanning the whole catalogue", func(t *testing.T) {
		reset(t)
		const jobs = 10000
		until := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
		// One in a hundred jobs crosses each threshold. Narrowing the window
		// to two hours leaves the posted_at band empty.
		exec(t, `INSERT INTO jobs (source, external_id, url, title, public_slug, created_at, posted_at)
			SELECT 'test', 'age-' || g, 'https://example.test/' || g, 'Age', 'age-' || g,
			       CASE g % 100 WHEN 0 THEN $1::timestamptz - interval '90 days 1 hour'
			                    WHEN 1 THEN $1::timestamptz - interval '100 days'
			                    ELSE $1::timestamptz END,
			       CASE WHEN g % 100 = 1 THEN $1::timestamptz - interval '15 days 3 hours' END
			FROM generate_series(1, $2::int) g`, until, jobs)
		exec(t, "ANALYZE jobs")
		for _, window := range []time.Duration{4 * time.Hour, 2 * time.Hour} {
			for _, after := range []int64{0, jobs / 2, jobs * 9 / 10} {
				read, plan := explainRowsRead(t, pool, "jobs", enqueueSearchAgeCrossings,
					int32(50), after, until.Add(-window), int32(90), until, int32(15))
				t.Logf("window %s after %d: read %.0f jobs rows, plan: %s", window, after, read, plan)
				if read == 0 || read > jobs/4 {
					t.Errorf("read %.0f of %d jobs for a sparse age chunk", read, jobs)
				}
			}
		}
	})

	t.Run("a blocked age crossing does not hold an earlier job's outbox entry", func(t *testing.T) {
		reset(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		until := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
		const first, last int64 = 40, 9500
		exec(t, `INSERT INTO jobs (id, source, external_id, url, title, public_slug, created_at)
			OVERRIDING SYSTEM VALUE VALUES
			($1, 'test', 'first', 'https://example.test/first', 'First', 'job-first', $3),
			($2, 'test', 'last', 'https://example.test/last', 'Last', 'job-last', $3)`,
			first, last, until.Add(-90*24*time.Hour-time.Hour))
		clearOutbox(t, pool)

		// The pass inserts in job ID order. Hold the second key uncommitted:
		// even ON CONFLICT DO NOTHING must wait to learn whether it exists.
		holder, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = holder.Rollback(ctx) }()
		if err := New(holder).EnqueueSearchOutbox(ctx, last); err != nil {
			t.Fatal(err)
		}
		conn, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		pid := conn.Conn().PgConn().PID()
		done := make(chan error, 1)
		go func() {
			_, err := enqueueAgeCrossings(ctx, New(conn),
				pgtype.Timestamptz{Time: until.Add(-2 * time.Hour), Valid: true},
				pgtype.Timestamptz{Time: until, Valid: true})
			conn.Release()
			done <- err
		}()
		obsWaitBlocked(t, ctx, pool, pid, done)

		writer, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = writer.Rollback(ctx) }()
		if _, err := writer.Exec(ctx, `SET LOCAL lock_timeout = '1s'`); err != nil {
			t.Fatal(err)
		}
		writeErr := New(writer).EnqueueSearchOutbox(ctx, first)
		if err := writer.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		// A writer reaching the first job ahead of an out-of-order pass would
		// also succeed. Check that the pass itself already committed that row.
		var blocked, committed bool
		if err := holder.QueryRow(ctx, `SELECT pg_backend_pid() = ANY(pg_blocking_pids($1)),
			EXISTS (SELECT 1 FROM search_outbox WHERE job_id = $2)`, pid, first).Scan(&blocked, &committed); err != nil {
			t.Fatal(err)
		}
		if err := holder.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if !blocked {
			t.Fatal("the age pass was not waiting on the last job")
		}
		if writeErr != nil || !committed {
			t.Fatalf("while the last job was blocked: write to first job = %v, first entry committed = %t", writeErr, committed)
		}
	})

	// What cmd/reindex's overlap exists for: a crossing skipped because a drain wave held the
	// job's entry is queued by the next run, whose window reaches back over it.
	t.Run("a crossing skipped under an in-flight wave is caught by the overlapping next run", func(t *testing.T) {
		reset(t)
		id := insertChunkTestJob(t, pool, "held-aged", "acme")
		exec(t, "UPDATE jobs SET created_at = $1 WHERE id = $2", ts(-90*24*time.Hour-10*time.Minute), id)
		clearOutbox(t, pool)
		exec(t, "INSERT INTO search_outbox (job_id, job_posted_at, claimed_at) VALUES ($1, now(), now())", id)
		var held int64
		if err := pool.QueryRow(ctx, "SELECT id FROM search_outbox WHERE job_id = $1", id).Scan(&held); err != nil {
			t.Fatal(err)
		}
		run := func(since, until time.Duration) {
			t.Helper()
			enqueueTimeCrossings(t, q, ts(since), ts(until))
		}
		run(-time.Hour, -time.Minute) // covers the crossing, meets the held entry
		completeSearchEntry(t, q, held, id)
		if got := searchOutboxCount(t, pool, id); got != 0 {
			t.Fatalf("entries left once the wave completed = %d, want 0: the first run must not have re-stamped the held entry", got)
		}
		run(-time.Minute-time.Hour, 0) // the next run: its cursor minus the overlap
		if got := searchOutboxCount(t, pool, id); got != 1 {
			t.Errorf("crossing queued %d times after the overlapping run, want 1", got)
		}
	})

	t.Run("a view-count rollup moves view_count without queuing the job", func(t *testing.T) {
		reset(t)
		id := insertChunkTestJob(t, pool, "viewed", "acme")
		clearOutbox(t, pool)

		if err := q.ApplyViews(ctx, ApplyViewsParams{
			Days: []pgtype.Date{{Time: time.Now(), Valid: true}}, JobIds: []int64{id},
			Uniques: []int32{2}, PageUniques: []int32{1}, AgentUniques: []int32{3},
		}); err != nil {
			t.Fatalf("apply views: %v", err)
		}
		// cmd/rollup-views writes view_count to the index itself; queuing it flooded the drain.
		if got := searchOutboxCount(t, pool, id); got != 0 {
			t.Errorf("job queued %d after views, want 0", got)
		}
		rows, err := q.GetJobViewCounts(ctx, []int64{id})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ViewCount != 5 {
			t.Errorf("view counts = %+v, want one row with 5", rows)
		}
	})
}

func clearOutbox(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), "TRUNCATE search_outbox"); err != nil {
		t.Fatalf("truncate search_outbox: %v", err)
	}
}
