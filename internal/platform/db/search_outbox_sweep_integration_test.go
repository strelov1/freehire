//go:build integration

// Integration test for ReapIneligibleSearchOutboxAfter, the daily cleanup's step: it walks
// the queue by id below a ceiling, deletes the entries Claim can never take, and hands back
// the cursor for the next step. Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

func TestReapIneligibleSearchOutboxAfterWalksByCursorBelowTheCeiling(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	enqueue := func(name string, closed bool) int64 {
		job, err := ingestUpsert(ctx, q, ingestParams("acme:"+name, name))
		if err != nil {
			t.Fatalf("upsert %s: %v", name, err)
		}
		if err := q.EnqueueSearchOutbox(ctx, job.ID); err != nil {
			t.Fatalf("enqueue %s: %v", name, err)
		}
		if closed {
			if _, err := pool.Exec(ctx, `UPDATE jobs SET closed_at = now() WHERE id = $1`, job.ID); err != nil {
				t.Fatalf("close %s: %v", name, err)
			}
		}
		return job.ID
	}
	open := enqueue("open", false)
	canon := enqueue("canon", false)
	enqueue("closed-1", true)
	repost := enqueue("repost", false)
	if _, err := pool.Exec(ctx, `UPDATE jobs SET duplicate_of_role = $1 WHERE id = $2`, canon, repost); err != nil {
		t.Fatalf("mark repost as duplicate: %v", err)
	}
	// An open, canonical, private job (a user's pasted JD): claim skips it, so only the
	// reaper can ever remove its entry.
	private := enqueue("private", false)
	if _, err := pool.Exec(ctx, `UPDATE jobs SET is_private = true WHERE id = $1`, private); err != nil {
		t.Fatalf("mark private: %v", err)
	}
	// A dead-lettered entry whose job ALSO closed is ineligible on both counts and must still
	// survive: failed_at is the record of repeated failure that freehire_queue_dead_letters
	// reports, so reaping it would erase the evidence rather than the garbage.
	dead := enqueue("dead", true)
	if _, err := pool.Exec(ctx, `UPDATE search_outbox SET failed_at = now() WHERE job_id = $1`, dead); err != nil {
		t.Fatalf("dead-letter: %v", err)
	}
	enqueue("closed-2", true)

	ceiling, err := q.SearchOutboxMaxID(ctx)
	if err != nil {
		t.Fatalf("max id: %v", err)
	}
	// Enqueued after the ceiling was taken: this run leaves it for the next one.
	late := enqueue("late", true)

	// Two live entries per step: (open, closed-1), (repost, canon), since marking the repost
	// re-queues its canonical job under a new id, then (private, closed-2) since the
	// dead-lettered entry is never a candidate, then nothing below the ceiling.
	var cursor int64
	var steps []string
	for range 4 {
		step, err := q.ReapIneligibleSearchOutboxAfter(ctx, ReapIneligibleSearchOutboxAfterParams{
			AfterID: cursor, Ceiling: ceiling, MaxRows: 2,
		})
		if err != nil {
			t.Fatalf("step after %d: %v", cursor, err)
		}
		steps = append(steps, fmt.Sprintf("reaped=%d done=%t", step.Reaped, step.LastID == 0))
		if step.LastID == 0 {
			break
		}
		if step.LastID <= cursor || step.LastID > ceiling {
			t.Fatalf("cursor moved from %d to %d (ceiling %d)", cursor, step.LastID, ceiling)
		}
		cursor = step.LastID
	}
	want := []string{"reaped=1 done=false", "reaped=1 done=false", "reaped=2 done=false", "reaped=0 done=true"}
	if !slices.Equal(steps, want) {
		t.Fatalf("steps = %v, want %v", steps, want)
	}

	rows, err := pool.Query(ctx, `SELECT job_id FROM search_outbox ORDER BY job_id`)
	if err != nil {
		t.Fatalf("list surviving: %v", err)
	}
	defer rows.Close()
	var surviving []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		surviving = append(surviving, id)
	}
	if wantLeft := []int64{open, canon, dead, late}; !slices.Equal(surviving, wantLeft) {
		t.Fatalf("surviving jobs = %v, want %v (open, canonical, dead-lettered, enqueued after the ceiling)", surviving, wantLeft)
	}
}
