//go:build integration

package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

// completeSearchEntry completes entry the way the drain does once the document of job is indexed. The
// wave is taken to hold the entry still and to have read the job as it is now, so only a re-stamped
// entry survives.
func completeSearchEntry(t *testing.T, q *Queries, entry, job int64) {
	t.Helper()
	ctx := context.Background()
	var claimedAt, updatedAt pgtype.Timestamptz
	if err := q.db.QueryRow(ctx, `SELECT o.claimed_at, j.updated_at FROM search_outbox o JOIN jobs j ON j.id = o.job_id
	                              WHERE j.id = $1`, job).Scan(&claimedAt, &updatedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CompleteSearchOutbox(ctx, CompleteSearchOutboxParams{
		Ids: []int64{entry}, JobIds: []int64{job},
		ClaimedAt: []pgtype.Timestamptz{claimedAt}, JobsUpdatedAt: []pgtype.Timestamptz{updatedAt},
	}); err != nil {
		t.Fatalf("complete entry %d: %v", entry, err)
	}
}

// What becomes of a wave's entries once its documents are indexed depends on what happened to their
// jobs since the wave read them. A change that is not in the document must reach a later claim.
func TestCompleteSearchOutboxKeepsWhatChangedInFlight(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)
	exec := func(sql string, job int64) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, job); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	enqueue := func(job int64) {
		t.Helper()
		if err := q.EnqueueSearchOutbox(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() map[int64]ClaimSearchOutboxBatchRow {
		t.Helper()
		rows, err := q.ClaimSearchOutboxBatch(ctx, ClaimSearchOutboxBatchParams{LeaseSeconds: 3600, BatchSize: 100})
		if err != nil {
			t.Fatal(err)
		}
		byJob := make(map[int64]ClaimSearchOutboxBatchRow, len(rows))
		for _, row := range rows {
			byJob[row.JobID] = row
		}
		return byJob
	}
	rename := func(job int64) { exec(`UPDATE jobs SET title = 'Renamed', updated_at = now() WHERE id = $1`, job) }
	claimAgain := func(job int64) { exec(`UPDATE search_outbox SET claimed_at = now() WHERE job_id = $1`, job) }

	const closed = "it closed"
	cases := []struct {
		name   string
		change func(job int64)
		left   bool // the entry survives the end of the wave
		free   bool // and the next claim takes it
	}{
		{"nothing happened", func(int64) {}, false, false},
		{"the crawler changed it and met the held entry", func(job int64) { rename(job); enqueue(job) }, true, true},
		{"its entry was re-stamped, updated_at stayed", func(job int64) {
			if err := q.RequeueSearchOutbox(ctx, job); err != nil {
				t.Fatal(err)
			}
		}, true, true},
		{closed, func(job int64) { exec(`UPDATE jobs SET closed_at = now(), updated_at = now() WHERE id = $1`, job) }, true, false},
		{"another drain claimed it once the lease ran out", claimAgain, true, false},
		{"it changed, then another drain claimed it", func(job int64) { rename(job); claimAgain(job) }, true, false},
	}
	jobs := map[string]int64{}
	for i, c := range cases {
		jobs[c.name] = insertJob(t, pool, "wave-"+string(rune('a'+i)))
	}
	clearOutbox(t, pool)
	for _, job := range jobs {
		enqueue(job)
	}
	var wave CompleteSearchOutboxParams
	for job, entry := range claim() {
		row, err := q.GetJob(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		wave.Ids = append(wave.Ids, entry.ID)
		wave.JobIds = append(wave.JobIds, job)
		wave.ClaimedAt = append(wave.ClaimedAt, entry.ClaimedAt)
		wave.JobsUpdatedAt = append(wave.JobsUpdatedAt, row.UpdatedAt)
	}
	if len(wave.Ids) != len(cases) {
		t.Fatalf("claimed %d entries, want %d", len(wave.Ids), len(cases))
	}

	for _, c := range cases {
		c.change(jobs[c.name])
	}
	if early := claim(); len(early) != 0 {
		t.Errorf("%d entries were free while the wave was in flight, want none", len(early))
	}
	kept, err := q.CompleteSearchOutbox(ctx, wave)
	if err != nil {
		t.Fatal(err)
	}
	if kept != 3 {
		t.Errorf("the wave kept %d entries, want the renamed, the re-stamped and the closed one", kept)
	}

	next := claim()
	for _, c := range cases {
		if got := searchOutboxCount(t, pool, jobs[c.name]) == 1; got != c.left {
			t.Errorf("%s: entry left = %v, want %v", c.name, got, c.left)
		}
		if _, got := next[jobs[c.name]]; got != c.free {
			t.Errorf("%s: free for the next claim = %v, want %v", c.name, got, c.free)
		}
	}
	// The entry of the closed job is what its reopening relies on.
	exec(`UPDATE jobs SET closed_at = NULL, updated_at = now() WHERE id = $1`, jobs[closed])
	enqueue(jobs[closed])
	if _, got := claim()[jobs[closed]]; !got {
		t.Error("the closed job is not queued once it is reopened")
	}
}
