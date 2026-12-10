//go:build integration

// Integration tests for dbStore — the composed writes (LockJobForApply + MarkJobApplied +
// queue retirement, all one transaction) that can only be verified against a real Postgres.
// Run with: go test -tags=integration ./cmd/auto-apply/
package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func truncateForAutoApply(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		"TRUNCATE auto_apply_queue, applications, user_jobs, users, jobs RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
}

func insertUserForTest(t *testing.T, pool *pgxpool.Pool, email string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), "INSERT INTO users (email) VALUES ($1) RETURNING id", email).Scan(&id); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	return id
}

// insertCVForTest creates the tailored CV row a claimable queue entry must reference
// (auto_apply_queue_tailored_cv_id_fkey), the same row the SetPreview test creates inline.
func insertCVForTest(t *testing.T, pool *pgxpool.Pool, user int64) uuid.UUID {
	t.Helper()
	var cvID uuid.UUID
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO cvs (user_id, title, data) VALUES ($1, 'CV', '{}') RETURNING id`, user).Scan(&cvID); err != nil {
		t.Fatalf("insert cv: %v", err)
	}
	return cvID
}

func insertJobForTest(t *testing.T, pool *pgxpool.Pool, externalID string) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(context.Background(),
		`INSERT INTO jobs (source, external_id, url, title, description, public_slug, company_slug)
		 VALUES ('greenhouse', $1, 'https://job-boards.greenhouse.io/acme/jobs/1', 'A job', 'Build things.', 'job-' || $1, 'acme') RETURNING id`,
		externalID).Scan(&id)
	if err != nil {
		t.Fatalf("insert job: %v", err)
	}
	return id
}

func TestDBStore_Submit(t *testing.T) {
	pool := testdb.Pool(t)
	store := newDBStore(pool)
	ctx := context.Background()

	t.Run("records the application and retires the queue entry together", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "submit@example.test")
		job := insertJobForTest(t, pool, "submit-job")
		var queueID int64
		if err := pool.QueryRow(ctx, "INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2) RETURNING id", user, job).Scan(&queueID); err != nil {
			t.Fatal(err)
		}

		if err := store.Submit(ctx, autoapply.Claimed{QueueID: queueID, UserID: user, JobID: job}); err != nil {
			t.Fatalf("Submit: %v", err)
		}

		var appliedAt any
		if err := pool.QueryRow(ctx, "SELECT applied_at FROM applications WHERE user_id = $1 AND job_id = $2", user, job).Scan(&appliedAt); err != nil {
			t.Fatalf("application not recorded: %v", err)
		}
		if appliedAt == nil {
			t.Error("applied_at is null, want it set")
		}

		// internal/engage/nudge's auto-apply-submitted MATCH scan keys on this exact
		// (kind, source) pair — see add-auto-apply-outcome-notifications.
		var eventSource string
		if err := pool.QueryRow(ctx,
			"SELECT source FROM application_events WHERE user_id = $1 AND job_id = $2 AND kind = 'applied'",
			user, job).Scan(&eventSource); err != nil {
			t.Fatalf("applied event not recorded: %v", err)
		}
		if eventSource != "auto_apply" {
			t.Errorf("applied event source = %q, want %q", eventSource, "auto_apply")
		}

		var queueRows int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM auto_apply_queue WHERE id = $1", queueID).Scan(&queueRows); err != nil {
			t.Fatal(err)
		}
		if queueRows != 0 {
			t.Errorf("queue rows = %d, want 0 — the entry must be retired", queueRows)
		}
	})

	// The spec's "never twice" requirement: MarkJobApplied is idempotent (ON CONFLICT DO
	// UPDATE), so even a reprocessed attempt for an already-applied pair must not bump
	// applied_count a second time or create a second applications row.
	t.Run("a pair that already has a submitted application is not double-counted", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "twice@example.test")
		job := insertJobForTest(t, pool, "twice-job")
		var firstQueueID, secondQueueID int64
		if err := pool.QueryRow(ctx, "INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2) RETURNING id", user, job).Scan(&firstQueueID); err != nil {
			t.Fatal(err)
		}

		if err := store.Submit(ctx, autoapply.Claimed{QueueID: firstQueueID, UserID: user, JobID: job}); err != nil {
			t.Fatalf("first Submit: %v", err)
		}

		// Simulate a second attempt reaching Submit for the same pair (e.g. a second
		// queue row inserted before the first's completion was visible elsewhere).
		if err := pool.QueryRow(ctx, "INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2) RETURNING id", user, job).Scan(&secondQueueID); err != nil {
			t.Fatal(err)
		}
		if err := store.Submit(ctx, autoapply.Claimed{QueueID: secondQueueID, UserID: user, JobID: job}); err != nil {
			t.Fatalf("second Submit: %v", err)
		}

		var applications int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM applications WHERE user_id = $1 AND job_id = $2", user, job).Scan(&applications); err != nil {
			t.Fatal(err)
		}
		if applications != 1 {
			t.Errorf("applications = %d, want exactly 1 (idempotent re-apply, not a duplicate)", applications)
		}

		var appliedCount int
		if err := pool.QueryRow(ctx, "SELECT applied_count FROM jobs WHERE id = $1", job).Scan(&appliedCount); err != nil {
			t.Fatal(err)
		}
		if appliedCount != 1 {
			t.Errorf("jobs.applied_count = %d, want 1 (must not double-bump on the second Submit)", appliedCount)
		}
	})

	t.Run("Park records the reasons without touching user_jobs", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "park@example.test")
		job := insertJobForTest(t, pool, "park-job")
		var queueID int64
		if err := pool.QueryRow(ctx, "INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2) RETURNING id", user, job).Scan(&queueID); err != nil {
			t.Fatal(err)
		}

		unmapped := []autoapply.UnmappedField{{ID: "question_1", Label: "Why us?", Required: true, Reason: "no known answer"}}
		if err := store.Park(ctx, queueID, unmapped, "1 required question unanswered"); err != nil {
			t.Fatalf("Park: %v", err)
		}

		var userJobsRows int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM user_jobs WHERE user_id = $1 AND job_id = $2", user, job).Scan(&userJobsRows); err != nil {
			t.Fatal(err)
		}
		if userJobsRows != 0 {
			t.Errorf("user_jobs rows = %d, want 0 — parking must not touch tracking", userJobsRows)
		}

		var stillQueued int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM auto_apply_queue WHERE id = $1 AND blocked_at IS NOT NULL", queueID).Scan(&stillQueued); err != nil {
			t.Fatal(err)
		}
		if stillQueued != 1 {
			t.Error("queue entry not marked blocked")
		}
	})
}

// insertTailoredQueueRowForTest inserts a tailored, unreviewed entry — dbStore.
// ClaimForPreview's own claimable shape (openspec/changes/archive/2026-09-05-auto-apply-review-tracking).
func insertTailoredQueueRowForTest(t *testing.T, pool *pgxpool.Pool, user, job int64) int64 {
	t.Helper()
	var cvID uuid.UUID
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO cvs (user_id, title, data) VALUES ($1, 'CV', '{}') RETURNING id`, user).Scan(&cvID); err != nil {
		t.Fatalf("insert cv: %v", err)
	}
	var queueID int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO auto_apply_queue (user_id, job_id, tailored_cv_id) VALUES ($1, $2, $3) RETURNING id`,
		user, job, cvID).Scan(&queueID); err != nil {
		t.Fatalf("insert tailored queue row: %v", err)
	}
	return queueID
}

func TestDBStore_ClaimForPreviewAndSetPreview(t *testing.T) {
	pool := testdb.Pool(t)
	store := newDBStore(pool)
	ctx := context.Background()

	t.Run("ClaimForPreview leases a tailored, unreviewed entry", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "preview-claim@example.test")
		job := insertJobForTest(t, pool, "preview-claim-job")
		queueID := insertTailoredQueueRowForTest(t, pool, user, job)

		claimed, err := store.ClaimForPreview(ctx, 10, 300)
		if err != nil {
			t.Fatalf("ClaimForPreview: %v", err)
		}
		if len(claimed) != 1 || claimed[0].QueueID != queueID {
			t.Fatalf("claimed = %+v, want the one tailored entry", claimed)
		}
	})

	t.Run("SetPreview persists the preview and records a notification once", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "preview-set@example.test")
		job := insertJobForTest(t, pool, "preview-set-job")
		queueID := insertTailoredQueueRowForTest(t, pool, user, job)

		preview := autoapply.ResolvedPreview{
			Fields:  []autoapply.PreviewField{{Label: "First name", Value: "Ada"}},
			Pending: []autoapply.PreviewPending{{Label: "Desired salary"}},
		}
		// Twice: a re-tailor recomputes the preview, and must not notify again.
		for range 2 {
			if err := store.SetPreview(ctx, autoapply.Claimed{QueueID: queueID}, preview); err != nil {
				t.Fatalf("SetPreview: %v", err)
			}
		}

		var stored []byte
		if err := pool.QueryRow(ctx, "SELECT resolved_preview FROM auto_apply_queue WHERE id = $1", queueID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if len(stored) == 0 {
			t.Error("resolved_preview was not persisted")
		}

		var notifCount int
		var notifKind string
		if err := pool.QueryRow(ctx,
			"SELECT count(*), max(kind) FROM user_notifications WHERE user_id = $1", user).
			Scan(&notifCount, &notifKind); err != nil {
			t.Fatal(err)
		}
		if notifCount != 1 {
			t.Errorf("notifications = %d, want 1", notifCount)
		}
		if notifKind != "auto_apply_ready_for_review" {
			t.Errorf("notification kind = %q, want auto_apply_ready_for_review", notifKind)
		}
	})

	t.Run("SetPreview approves an entry that asks the candidate nothing, unless they confirm each", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		preview := autoapply.ResolvedPreview{
			Fields:  []autoapply.PreviewField{{Label: "First name", Value: "Ada"}},
			Pending: []autoapply.PreviewPending{{Label: "Why us?", WillDraftAtSubmission: true}},
		}
		for _, confirmEach := range []bool{false, true} {
			user := insertUserForTest(t, pool, fmt.Sprintf("preview-auto-%v@example.test", confirmEach))
			if _, err := pool.Exec(ctx, "UPDATE users SET auto_apply_confirm_each = $2 WHERE id = $1", user, confirmEach); err != nil {
				t.Fatal(err)
			}
			queueID := insertTailoredQueueRowForTest(t, pool, user, insertJobForTest(t, pool, fmt.Sprintf("preview-auto-job-%v", confirmEach)))
			if err := store.SetPreview(ctx, autoapply.Claimed{QueueID: queueID}, preview); err != nil {
				t.Fatalf("SetPreview: %v", err)
			}
			var decision *string
			var notified int
			if err := pool.QueryRow(ctx, `SELECT review_decision, (SELECT count(*) FROM user_notifications WHERE user_id = $2)
				FROM auto_apply_queue WHERE id = $1`, queueID, user).Scan(&decision, &notified); err != nil {
				t.Fatal(err)
			}
			if approved := decision != nil && *decision == "approved"; approved == confirmEach {
				t.Errorf("confirm_each=%v: review_decision = %v", confirmEach, decision)
			}
			if wantNotified := map[bool]int{false: 0, true: 1}[confirmEach]; notified != wantNotified {
				t.Errorf("confirm_each=%v: notifications = %d, want %d", confirmEach, notified, wantNotified)
			}
		}
	})

	t.Run("SetPreview against an already-approved entry writes nothing and does not notify", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "preview-decided@example.test")
		job := insertJobForTest(t, pool, "preview-decided-job")
		queueID := insertTailoredQueueRowForTest(t, pool, user, job)
		if _, err := pool.Exec(ctx, "UPDATE auto_apply_queue SET review_decision = 'approved' WHERE id = $1", queueID); err != nil {
			t.Fatal(err)
		}

		preview := autoapply.ResolvedPreview{Fields: []autoapply.PreviewField{{Label: "First name", Value: "Ada"}}}
		if err := store.SetPreview(ctx, autoapply.Claimed{QueueID: queueID}, preview); err != nil {
			t.Fatalf("SetPreview: %v", err)
		}

		var notifCount int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM user_notifications WHERE user_id = $1", user).Scan(&notifCount); err != nil {
			t.Fatal(err)
		}
		if notifCount != 0 {
			t.Errorf("notifications = %d, want 0 — an already-decided entry must not notify", notifCount)
		}
	})
}

// ParkPreview and FailPreview write for the claim that holds the entry and for no other.
func TestDBStore_PreviewParkAndFailAreFenced(t *testing.T) {
	pool := testdb.Pool(t)
	store := newDBStore(pool)
	ctx := context.Background()

	claimOne := func(t *testing.T, email string) autoapply.Claimed {
		t.Helper()
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, email)
		insertTailoredQueueRowForTest(t, pool, user, insertJobForTest(t, pool, email+"-job"))
		claimed, err := store.ClaimForPreview(ctx, 10, 0)
		if err != nil || len(claimed) != 1 {
			t.Fatalf("ClaimForPreview = %+v, %v, want one entry", claimed, err)
		}
		return claimed[0]
	}
	state := func(t *testing.T, id int64) (blocked, failed bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT blocked_at IS NOT NULL, preview_failed_at IS NOT NULL FROM auto_apply_queue WHERE id = $1", id).Scan(&blocked, &failed); err != nil {
			t.Fatal(err)
		}
		return blocked, failed
	}

	t.Run("the current claim parks and dead-letters", func(t *testing.T) {
		c := claimOne(t, "preview-fence-own@example.test")
		if err := store.ParkPreview(ctx, c, "requires_captcha"); err != nil {
			t.Fatal(err)
		}
		dead, err := store.FailPreview(ctx, c, "boom", 1)
		if err != nil || !dead {
			t.Fatalf("FailPreview = %v, %v, want dead-lettered", dead, err)
		}
		if blocked, failed := state(t, c.QueueID); !blocked || !failed {
			t.Errorf("blocked=%v failed=%v, want both", blocked, failed)
		}
	})

	t.Run("a superseded claim writes nothing", func(t *testing.T) {
		c := claimOne(t, "preview-fence-old@example.test")
		if _, err := pool.Exec(ctx, "UPDATE auto_apply_queue SET claimed_at = claimed_at + interval '1 second' WHERE id = $1", c.QueueID); err != nil {
			t.Fatal(err)
		}
		if err := store.ParkPreview(ctx, c, "requires_captcha"); err != nil {
			t.Fatal(err)
		}
		dead, err := store.FailPreview(ctx, c, "boom", 1)
		if err != nil || dead {
			t.Fatalf("FailPreview = %v, %v, want a silent no-op", dead, err)
		}
		if blocked, failed := state(t, c.QueueID); blocked || failed {
			t.Errorf("blocked=%v failed=%v, want neither", blocked, failed)
		}
	})
}

// Withdraw retires the row and records `cancelled` with the reason, the same event shape
// CancelAutoApplyEntriesForClosedJobs writes — a later reader of the history cannot tell the
// board's own word from our catalogue's close, which is right: they are the same fact.
func TestDBStore_Withdraw(t *testing.T) {
	pool := testdb.Pool(t)
	store := newDBStore(pool)
	ctx := context.Background()

	t.Run("deletes an unreviewed row and records why", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "withdraw-unreviewed@example.test")
		job := insertJobForTest(t, pool, "withdraw-unreviewed")
		cvID := insertCVForTest(t, pool, user)
		var queueID int64
		if err := pool.QueryRow(ctx, "INSERT INTO auto_apply_queue (user_id, job_id, tailored_cv_id) VALUES ($1, $2, $3) RETURNING id", user, job, cvID).Scan(&queueID); err != nil {
			t.Fatalf("insert queue entry: %v", err)
		}

		// The preview pass reaches an unreviewed entry: obtain the claim the way the runner
		// does, so ClaimForPreview is what supplies the timestamp the fence compares. A
		// hand-stamped claimed_at would keep passing if that copy were ever dropped.
		claimed, err := store.ClaimForPreview(ctx, 10, 3600)
		if err != nil || len(claimed) != 1 || claimed[0].QueueID != queueID {
			t.Fatalf("ClaimForPreview = %+v, %v, want the one unreviewed entry", claimed, err)
		}
		if claimed[0].ClaimedAt.IsZero() {
			t.Fatal("ClaimForPreview left ClaimedAt zero: the withdrawal fence has nothing to compare")
		}
		if err := store.Withdraw(ctx, claimed[0], "posting_closed"); err != nil {
			t.Fatalf("Withdraw: %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM auto_apply_queue WHERE id = $1", queueID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("queue rows left = %d, want 0", n)
		}
		var kind, detail string
		if err := pool.QueryRow(ctx, "SELECT kind, detail::text FROM auto_apply_events WHERE queue_id = $1 ORDER BY id DESC LIMIT 1", queueID).Scan(&kind, &detail); err != nil {
			t.Fatalf("read event: %v", err)
		}
		if kind != "cancelled" || detail != `{"reason": "posting_closed"}` {
			t.Errorf("event = %s %s, want cancelled with the reason", kind, detail)
		}
	})

	t.Run("deletes an approved row under the worker's own claim", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "withdraw-approved@example.test")
		job := insertJobForTest(t, pool, "withdraw-approved")
		cvID := insertCVForTest(t, pool, user)
		var queueID int64
		if err := pool.QueryRow(ctx, `INSERT INTO auto_apply_queue (user_id, job_id, review_decision, tailored_cv_id) VALUES ($1, $2, 'approved', $3) RETURNING id`, user, job, cvID).Scan(&queueID); err != nil {
			t.Fatalf("insert queue entry: %v", err)
		}

		// Claim it for real, so the lease is the one the worker would hold.
		claimed, err := store.Claim(ctx, 10, 3600)
		if err != nil || len(claimed) != 1 || claimed[0].QueueID != queueID {
			t.Fatalf("Claim = %+v, %v, want the one approved entry", claimed, err)
		}
		if claimed[0].ClaimedAt.IsZero() {
			t.Fatal("Claim left ClaimedAt zero: the withdrawal fence has nothing to compare")
		}
		if err := store.Withdraw(ctx, claimed[0], "posting_closed"); err != nil {
			t.Fatalf("Withdraw: %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM auto_apply_queue WHERE id = $1", queueID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("queue rows left = %d, want 0", n)
		}
	})

	t.Run("refuses a claim another worker has since taken over", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "withdraw-stale@example.test")
		job := insertJobForTest(t, pool, "withdraw-stale")
		cvID := insertCVForTest(t, pool, user)
		var queueID int64
		if err := pool.QueryRow(ctx, `INSERT INTO auto_apply_queue (user_id, job_id, review_decision, tailored_cv_id) VALUES ($1, $2, 'approved', $3) RETURNING id`, user, job, cvID).Scan(&queueID); err != nil {
			t.Fatalf("insert queue entry: %v", err)
		}

		// Worker A claims; its lease then expires; worker B reclaims and is pressing submit.
		stale, err := store.Claim(ctx, 10, 3600)
		if err != nil || len(stale) != 1 {
			t.Fatalf("first Claim = %+v, %v", stale, err)
		}
		if _, err := pool.Exec(ctx, "UPDATE auto_apply_queue SET claimed_at = now() - interval '2 hours' WHERE id = $1", queueID); err != nil {
			t.Fatal(err)
		}
		fresh, err := store.Claim(ctx, 10, 3600)
		if err != nil || len(fresh) != 1 || !fresh[0].ClaimedAt.After(stale[0].ClaimedAt) {
			t.Fatalf("second Claim = %+v, %v, want a newer claim of the same row", fresh, err)
		}

		// A's late "posting closed" verdict must not delete B's in-flight attempt: B may
		// already have pressed submit, and the row is the only place its uncertainty can be
		// recorded.
		if err := store.Withdraw(ctx, stale[0], "posting_closed"); err == nil {
			t.Error("Withdraw on a stale claim = nil error, want it refused")
		}
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM auto_apply_queue WHERE id = $1", queueID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("queue rows left = %d, want 1", n)
		}
		// B's own withdrawal still works: the fence is on the claim, not on the row.
		if err := store.Withdraw(ctx, fresh[0], "posting_closed"); err != nil {
			t.Errorf("Withdraw on the current claim = %v, want it to succeed", err)
		}
	})

	t.Run("never deletes an uncertain submission", func(t *testing.T) {
		truncateForAutoApply(t, pool)
		user := insertUserForTest(t, pool, "withdraw-uncertain@example.test")
		job := insertJobForTest(t, pool, "withdraw-uncertain")
		var queueID int64
		if err := pool.QueryRow(ctx, `INSERT INTO auto_apply_queue (user_id, job_id, review_decision, submit_uncertain_at) VALUES ($1, $2, 'approved', now()) RETURNING id`, user, job).Scan(&queueID); err != nil {
			t.Fatalf("insert queue entry: %v", err)
		}
		var claimedAt time.Time
		if err := pool.QueryRow(ctx, "UPDATE auto_apply_queue SET claimed_at = now() WHERE id = $1 RETURNING claimed_at", queueID).Scan(&claimedAt); err != nil {
			t.Fatal(err)
		}

		// The refusal is an error, not a silent no-op: a Withdraw that reported success here
		// would have the runner count a withdrawal for a row that is still in the queue.
		if err := store.Withdraw(ctx, autoapply.Claimed{QueueID: queueID, ClaimedAt: claimedAt}, "posting_closed"); err == nil {
			t.Error("Withdraw on an uncertain submission = nil error, want it refused")
		}
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM auto_apply_queue WHERE id = $1", queueID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("queue rows left = %d, want 1 — the row is the only record that the employer may hold it", n)
		}
	})
}
