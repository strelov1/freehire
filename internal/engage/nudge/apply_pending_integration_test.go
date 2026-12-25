//go:build integration

package nudge

import (
	"context"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// ListApplyPendingCandidates returns a prepared, unsent application on an open job once it
// is old enough and still inside the window, and nothing for an account reminded within the
// cooldown.
func TestListApplyPendingCandidates(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	queries := db.New(pool)
	args := db.ListApplyPendingCandidatesParams{MinAgeDays: 2, WindowDays: 10, CooldownDays: 3}

	seed := func(key, stage string, age time.Duration, open, applied bool) (int64, int64) {
		t.Helper()
		userID := seedNudgeIntegrationUser(t, pool, key+"@example.test")
		jobID := seedClosedJob(t, pool, key)
		if open {
			if _, err := pool.Exec(ctx, `UPDATE jobs SET closed_at = NULL WHERE id = $1`, jobID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO applications (user_id, job_id, stage, applied_at, created_at)
			 VALUES ($1, $2, $3, CASE WHEN $4 THEN now() END, now() - $5::interval)`,
			userID, jobID, stage, applied, age.String()); err != nil {
			t.Fatal(err)
		}
		return userID, jobID
	}
	day := 24 * time.Hour
	wantUser, wantJob := seed("ap-due", "preparing", 3*day, true, false)
	seed("ap-too-new", "preparing", day, true, false)
	seed("ap-too-old", "preparing", 12*day, true, false)
	seed("ap-closed", "preparing", 3*day, false, false)
	seed("ap-applied-stage", "applied", 3*day, true, true)
	seed("ap-applied-at", "preparing", 3*day, true, true)
	autoUser, autoJob := seed("ap-auto-apply", "preparing", 3*day, true, false)
	if _, err := pool.Exec(ctx, `INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2)`, autoUser, autoJob); err != nil {
		t.Fatal(err)
	}
	optedOut, _ := seed("ap-opted-out", "preparing", 3*day, true, false)
	if _, err := pool.Exec(ctx, `INSERT INTO notification_settings (user_id, enabled) VALUES ($1, false)`, optedOut); err != nil {
		t.Fatal(err)
	}
	// A cancelled reminder never reached anybody, so it does not start the cooldown.
	cancelledUser, cancelledJob := seed("ap-cancelled", "preparing", 3*day, true, false)
	if _, err := pool.Exec(ctx,
		`INSERT INTO application_nudges (user_id, job_id, kind, episode_key, status, created_at)
		 VALUES ($1, $2, 'apply_pending', now() - interval '20 days', 'cancelled', now() - interval '1 day')`,
		cancelledUser, cancelledJob); err != nil {
		t.Fatal(err)
	}
	cooledUser, cooledJob := seed("ap-cooldown", "preparing", 3*day, true, false)
	if _, err := pool.Exec(ctx,
		`INSERT INTO application_nudges (user_id, job_id, kind, episode_key, created_at)
		 VALUES ($1, $2, 'apply_pending', now() - interval '20 days', now() - interval '1 day')`,
		cooledUser, cooledJob); err != nil {
		t.Fatal(err)
	}

	rows, err := queries.ListApplyPendingCandidates(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]int64{}
	for _, row := range rows {
		got[row.UserID] = row.JobID.Int64
	}
	if len(got) != 2 || got[wantUser] != wantJob || got[cancelledUser] != cancelledJob {
		t.Fatalf("candidates = %+v, want user %d job %d and user %d job %d", rows, wantUser, wantJob, cancelledUser, cancelledJob)
	}

	// The match records it; the next pass finds the account inside its cooldown.
	r := New(queries, &fakeNotifier{}, DefaultConfig())
	if err := r.match(ctx, &Stats{}); err != nil {
		t.Fatal(err)
	}
	rows, err = queries.ListApplyPendingCandidates(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("candidates after a reminder = %+v, want none inside the cooldown", rows)
	}
}
