//go:build integration

package db

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

// completeSearchEntry completes entry the way the drain does once the document of job is indexed. The
// wave is taken to have read the job as it is now, so only a re-stamped entry survives.
func completeSearchEntry(t *testing.T, q *Queries, entry, job int64) {
	t.Helper()
	ctx := context.Background()
	row, err := q.GetJob(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CompleteSearchOutbox(ctx, CompleteSearchOutboxParams{
		Ids: []int64{entry}, JobIds: []int64{job}, JobsUpdatedAt: []pgtype.Timestamptz{row.UpdatedAt},
	}); err != nil {
		t.Fatalf("complete entry %d: %v", entry, err)
	}
}

// What becomes of a wave's entries once its documents are indexed depends on what happened to their
// jobs since the wave read them. A change that is not in the document must reach the next claim.
func TestCompleteSearchOutboxKeepsWhatChangedInFlight(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	enqueue := func(job int64) {
		t.Helper()
		if err := q.EnqueueSearchOutbox(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() []ClaimSearchOutboxBatchRow {
		t.Helper()
		rows, err := q.ClaimSearchOutboxBatch(ctx, ClaimSearchOutboxBatchParams{LeaseSeconds: 3600, BatchSize: 100})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}

	original := insertJob(t, pool, "original")
	meanwhile := []struct {
		name   string
		change func(job int64)
		stays  bool
	}{
		{"nothing happened", func(int64) {}, false},
		{"the crawler changed it and met the held entry", func(job int64) {
			exec(`UPDATE jobs SET title = 'Renamed', updated_at = now() WHERE id = $1`, job)
			enqueue(job)
		}, true},
		{"its entry was re-stamped, updated_at stayed", func(job int64) {
			if err := q.RequeueSearchOutbox(ctx, job); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"it closed", func(job int64) { exec(`UPDATE jobs SET closed_at = now(), updated_at = now() WHERE id = $1`, job) }, false},
		{"its entry was re-stamped, then it closed", func(job int64) {
			if err := q.RequeueSearchOutbox(ctx, job); err != nil {
				t.Fatal(err)
			}
			exec(`UPDATE jobs SET closed_at = now(), updated_at = now() WHERE id = $1`, job)
		}, false},
		{"it became a copy", func(job int64) {
			exec(`UPDATE jobs SET duplicate_of_role = $2, updated_at = now() WHERE id = $1`, job, original)
		}, false},
	}
	names := map[int64]string{}
	jobs := make([]int64, len(meanwhile))
	for i, c := range meanwhile {
		jobs[i] = insertJob(t, pool, "wave-"+string(rune('a'+i)))
		names[jobs[i]] = c.name
	}
	clearOutbox(t, pool)
	for _, job := range jobs {
		enqueue(job)
	}
	wave := claim()
	if len(wave) != len(jobs) {
		t.Fatalf("claimed %d entries, want %d", len(wave), len(jobs))
	}
	var arg CompleteSearchOutboxParams
	for _, entry := range wave {
		row, err := q.GetJob(ctx, entry.JobID)
		if err != nil {
			t.Fatal(err)
		}
		arg.Ids = append(arg.Ids, entry.ID)
		arg.JobIds = append(arg.JobIds, entry.JobID)
		arg.JobsUpdatedAt = append(arg.JobsUpdatedAt, row.UpdatedAt)
	}
	// The next wave is claimed while this one is in the engine, and must stay claimed.
	inNextWave := insertJob(t, pool, "next-wave")
	enqueue(inNextWave)
	if next := claim(); len(next) != 1 {
		t.Fatalf("the next wave claimed %d entries, want 1", len(next))
	}

	var want []int64
	for i, c := range meanwhile {
		c.change(jobs[i])
		if c.stays {
			want = append(want, jobs[i])
		}
	}
	for _, entry := range claim() {
		if name, held := names[entry.JobID]; held {
			t.Errorf("%s: its entry was free while the wave was in flight", name)
		}
	}
	kept, err := q.CompleteSearchOutbox(ctx, arg)
	if err != nil {
		t.Fatal(err)
	}
	if kept != int64(len(want)) {
		t.Errorf("kept %d entries, want %d", kept, len(want))
	}

	free := map[int64]bool{}
	for _, entry := range claim() {
		free[entry.JobID] = true
	}
	for _, job := range jobs {
		stays := slices.Contains(want, job)
		if got := searchOutboxCount(t, pool, job) == 1; got != stays {
			t.Errorf("%s: entry left = %v, want %v", names[job], got, stays)
		}
		if free[job] != stays {
			t.Errorf("%s: free for the next claim = %v, want %v", names[job], free[job], stays)
		}
	}
	if searchOutboxCount(t, pool, inNextWave) != 1 || free[inNextWave] {
		t.Error("completing one wave touched the entry of the next")
	}
}
