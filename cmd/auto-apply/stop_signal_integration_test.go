//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// stoppingSidecar tells the run to stop, as a deploy's SIGTERM does, while its submission is under
// way.
type stoppingSidecar struct {
	stop   context.CancelFunc
	status autoapply.SubmitStatus
}

func (s stoppingSidecar) Submit(context.Context, autoapply.Claimed, map[string]string) (autoapply.SidecarResult, error) {
	s.stop()
	return autoapply.SidecarResult{Status: s.status}, nil
}

type noAnswers struct{}

func (noAnswers) Answers(context.Context, int64) (map[string]string, error) { return nil, nil }

// The employer may already hold the application of an attempt the stop signal interrupted, and the
// database refuses a write on an ended context. Neither may leave the entry for the next run to
// submit again.
func TestRun_StopSignalLeavesNoSubmittedEntryClaimable(t *testing.T) {
	pool := testdb.Pool(t)
	store := newDBStore(pool)
	for status, recorded := range map[autoapply.SubmitStatus]string{
		autoapply.StatusUnconfirmed: "SELECT count(*) FROM auto_apply_queue WHERE submit_uncertain_at IS NOT NULL",
		autoapply.StatusApplied:     "SELECT count(*) FROM applications WHERE applied_at IS NOT NULL",
	} {
		t.Run(string(status), func(t *testing.T) {
			truncateForAutoApply(t, pool)
			user := insertUserForTest(t, pool, "stopped-run@example.test")
			job := insertJobForTest(t, pool, "stopped-run")
			if _, err := pool.Exec(context.Background(),
				"INSERT INTO auto_apply_queue (user_id, job_id, tailored_cv_id, review_decision) VALUES ($1, $2, $3, 'approved')",
				user, job, insertCVForTest(t, pool, user)); err != nil {
				t.Fatalf("insert queue entry: %v", err)
			}

			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			opts := autoapply.RunOptions{BatchSize: 1, LeaseSeconds: 3600, MaxAttempts: 3, Concurrency: 1, MaxPerRun: 1}
			if _, err := autoapply.Run(ctx, store, noAnswers{}, stoppingSidecar{stop, status}, opts); err != nil {
				t.Fatalf("Run: %v", err)
			}

			var n int
			if err := pool.QueryRow(context.Background(), recorded).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Errorf("recorded outcomes = %d, want 1", n)
			}
			// A lease of zero has run out for every row that could still be claimed.
			again, err := store.Claim(context.Background(), 10, 0)
			if err != nil {
				t.Fatalf("Claim: %v", err)
			}
			if len(again) != 0 {
				t.Errorf("the next run claims %d entries, want none", len(again))
			}
		})
	}
}
