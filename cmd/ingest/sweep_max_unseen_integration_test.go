//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ingest/pipeline"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// WantApply's terms forbid showing its postings an hour after the last successful refresh, so they
// close even when the run read nothing. A provider without that term must stay open.
func TestSweep_ClosesPostingsPastTheSourcesMaxUnseen(t *testing.T) {
	for name, stats := range map[string]pipeline.Stats{
		"failed": {Failed: 1, SkippedBoards: []string{""}},
		"cooled": {Cooled: 1, SkippedBoards: []string{""}},
		// Stopped before its first board (RunStats.Launched).
		"no board admitted": {},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			ctx := context.Background()
			q := db.New(pool)
			seed := func(source, id string, age time.Duration) int64 {
				t.Helper()
				if err := newDBStore(pool, 1, nil, nil, defaultSeenPolicy()).Save(ctx, sweepTestPosting(source, ":"+id, "Engineer "+id)); err != nil {
					t.Fatal(err)
				}
				row, err := q.GetJobBySourceExternalID(ctx, db.GetJobBySourceExternalIDParams{Source: source, ExternalID: ":" + id})
				if err != nil {
					t.Fatal(err)
				}
				ageJobForSweepTest(t, pool, row.ID, age)
				return row.ID
			}
			want := map[int64]bool{
				seed("wantapply", "expired", time.Hour): true,
				// Closes at the declared 30 minutes, which leave room for a cadence and a refresh.
				seed("wantapply", "past-window", 31*time.Minute): true,
				seed("wantapply", "fresh", 20*time.Minute):       false,
				seed("habr_career", "unlimited", 2*time.Hour):    false,
			}
			runStats := pipeline.RunStats{"wantapply": stats, "habr_career": stats}
			if failed := sweep(ctx, q, sources.Taxonomy(), runStats, newCrawledSet(), nil, false, false); failed != 0 {
				t.Fatalf("sweep failed = %d, want 0", failed)
			}
			for id, closed := range want {
				row, err := q.GetJob(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if row.ClosedAt.Valid != closed {
					t.Errorf("%s %s: closed = %t, want %t", row.Source, row.ExternalID, row.ClosedAt.Valid, closed)
				}
			}
		})
	}
}
