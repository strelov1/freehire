//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/application/appevent"
	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestDBStore_AlreadyApplied(t *testing.T) {
	pool := testdb.Pool(t)
	store := newDBStore(pool)
	ctx := context.Background()

	queued := func(t *testing.T, email, externalID string) autoapply.Claimed {
		t.Helper()
		truncateForAutoApply(t, pool)
		c := autoapply.Claimed{UserID: testdb.User(t, pool, email), JobID: insertJobForTest(t, pool, externalID)}
		if err := pool.QueryRow(ctx, "INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2) RETURNING id", c.UserID, c.JobID).Scan(&c.QueueID); err != nil {
			t.Fatal(err)
		}
		return c
	}

	t.Run("records the application as noticed, not as sent", func(t *testing.T) {
		c := queued(t, "already@example.test", "already-job")

		if err := store.AlreadyApplied(ctx, c); err != nil {
			t.Fatalf("AlreadyApplied: %v", err)
		}

		var stage, source string
		if err := pool.QueryRow(ctx,
			`SELECT a.stage, e.source FROM applications a
			   JOIN application_events e ON e.application_id = a.id AND e.kind = 'applied'
			  WHERE a.user_id = $1 AND a.job_id = $2 AND a.applied_at IS NOT NULL`,
			c.UserID, c.JobID).Scan(&stage, &source); err != nil {
			t.Fatalf("application not recorded: %v", err)
		}
		// internal/engage/nudge announces "auto-apply submitted your application" for auto_apply
		// events, which this is not known to be.
		if stage != "applied" || source != "system" {
			t.Errorf("stage=%q source=%q, want applied/system", stage, source)
		}

		var queueRows int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM auto_apply_queue WHERE id = $1", c.QueueID).Scan(&queueRows); err != nil {
			t.Fatal(err)
		}
		if queueRows != 0 {
			t.Errorf("queue rows = %d, want 0 — the entry must be retired", queueRows)
		}

		// The list reads this to show the attempt, under a name that claims no send of ours.
		ended, err := db.New(pool).ListRecentAutoApplySubmissions(ctx, c.UserID)
		if err != nil {
			t.Fatal(err)
		}
		if len(ended) != 1 || ended[0].Kind != "already_applied" {
			t.Errorf("recent endings = %+v, want one already_applied", ended)
		}
	})

	t.Run("keeps the date of an application recorded earlier", func(t *testing.T) {
		c := queued(t, "earlier@example.test", "earlier-job")
		earlier := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
		if _, err := db.New(pool).MarkJobApplied(ctx, db.MarkJobAppliedParams{
			UserID: c.UserID, JobID: c.JobID, At: pgtype.Timestamptz{Time: earlier, Valid: true}, EventSource: appevent.SourceUser,
		}); err != nil {
			t.Fatal(err)
		}

		if err := store.AlreadyApplied(ctx, c); err != nil {
			t.Fatalf("AlreadyApplied: %v", err)
		}

		var appliedAt time.Time
		if err := pool.QueryRow(ctx, "SELECT applied_at FROM applications WHERE user_id = $1 AND job_id = $2", c.UserID, c.JobID).Scan(&appliedAt); err != nil {
			t.Fatal(err)
		}
		if !appliedAt.Equal(earlier) {
			t.Errorf("applied_at = %v, want the earlier %v", appliedAt, earlier)
		}
	})
}
