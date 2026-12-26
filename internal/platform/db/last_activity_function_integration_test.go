//go:build integration

// Integration tests for application_last_activity and application_awaits_reply, the
// shared definitions behind every last_activity_at and every "is this still waiting
// on a reply" gate. Six statements read the function and a rule test pins that they do,
// but only a real Postgres shows the function itself is right — especially the cases
// where the inline copies had drifted from each other: mail on an application whose
// posting is gone, and a closed posting.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// readLastActivity evaluates the function on one application row.
func readLastActivity(t *testing.T, pool *pgxpool.Pool, appID int64) pgtype.Timestamptz {
	t.Helper()
	var got pgtype.Timestamptz
	if err := pool.QueryRow(context.Background(),
		`SELECT application_last_activity(a) FROM applications a WHERE a.id = $1`, appID).Scan(&got); err != nil {
		t.Fatalf("application_last_activity(%d): %v", appID, err)
	}
	return got
}

// applicationID returns the id of the caller's application for a job.
func applicationID(t *testing.T, pool *pgxpool.Pool, uid, jobID int64) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`SELECT id FROM applications WHERE user_id = $1 AND job_id = $2`, uid, jobID).Scan(&id); err != nil {
		t.Fatalf("application id: %v", err)
	}
	return id
}

// insertStageSet writes one stage_set event naming the application, from either side.
func insertStageSet(t *testing.T, pool *pgxpool.Pool, uid, appID, jobID int64, source string, at time.Time) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO application_events (user_id, application_id, job_id, company_slug, kind, signal, occurred_at, source)
	 VALUES ($1, $2, $3, 'example', 'stage_set', 'interview', $4, $5)`, uid, appID, jobID, at, source); err != nil {
		t.Fatalf("insert %s stage_set: %v", source, err)
	}
}

// TestLastActivityCountsTheEmployersMoveOnPostgres covers the input a Go unit test cannot
// check: an employer-sourced stage_set is activity and a candidate-sourced one is not.
func TestLastActivityCountsTheEmployersMoveOnPostgres(t *testing.T) {
	pool := startPostgres(t)
	uid := testdb.VerifiedUser(t, pool, "shared-clock-employer@example.test")
	jid := insertJob(t, pool, "shared-clock-employer")
	applied := time.Now().Add(-30 * 24 * time.Hour).UTC().Truncate(time.Second)
	applyAt(t, New(pool), uid, jid, applied)
	appID := applicationID(t, pool, uid, jid)

	candidateMove := applied.Add(10 * 24 * time.Hour)
	employerMove := applied.Add(20 * 24 * time.Hour)

	// The candidate's own stage edit is not a reply: the clock stays on the apply date.
	insertStageSet(t, pool, uid, appID, jid, "user", candidateMove)
	if got := readLastActivity(t, pool, appID); !got.Valid || !got.Time.Equal(applied) {
		t.Errorf("last_activity_at = %v after a candidate stage edit, want the apply date %v", got, applied)
	}

	// The employer's move is.
	insertStageSet(t, pool, uid, appID, jid, "employer", employerMove)
	if got := readLastActivity(t, pool, appID); !got.Valid || !got.Time.Equal(employerMove) {
		t.Errorf("last_activity_at = %v after an employer move, want %v", got, employerMove)
	}
}

// TestLastActivityReadsOrphanMailByApplication pins the board's own split: a
// posting-backed application reads mail by job_id, and once the posting is deleted
// (which clears emails.job_id and applications.job_id) the same mail is reached by
// application_id. A posting-only function would read an answered orphan as silent.
func TestLastActivityReadsOrphanMailByApplication(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	uid := testdb.VerifiedUser(t, pool, "shared-clock-orphan@example.test")
	jid := insertJob(t, pool, "shared-clock-orphan")
	applied := time.Now().Add(-30 * 24 * time.Hour).UTC().Truncate(time.Second)
	applyAt(t, New(pool), uid, jid, applied)
	appID := applicationID(t, pool, uid, jid)

	reply := applied.Add(5 * 24 * time.Hour)
	seedMail(t, pool, uid, mail{ExternalID: "orphan-reply", At: reply, JobID: jid})
	if _, err := pool.Exec(ctx, `UPDATE emails SET application_id = $2 WHERE user_id = $1 AND external_id = 'orphan-reply'`, uid, appID); err != nil {
		t.Fatalf("attach mail to application: %v", err)
	}

	// With the posting present the mail counts through job_id.
	if got := readLastActivity(t, pool, appID); !got.Valid || !got.Time.Equal(reply) {
		t.Fatalf("last_activity_at = %v with a posting, want the reply %v", got, reply)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM jobs WHERE id = $1`, jid); err != nil {
		t.Fatalf("delete posting: %v", err)
	}
	var jobID *int64
	if err := pool.QueryRow(ctx, `SELECT job_id FROM applications WHERE id = $1`, appID).Scan(&jobID); err != nil || jobID != nil {
		t.Fatalf("applications.job_id after the delete = %v err=%v, want NULL — the fixture no longer exercises the orphan branch", jobID, err)
	}
	if got := readLastActivity(t, pool, appID); !got.Valid || !got.Time.Equal(reply) {
		t.Errorf("last_activity_at = %v after the posting was deleted, want the reply %v — an answered orphan reads as silent", got, reply)
	}
}

// TestSilentCandidatesShareTheAwaitsReplyGate pins the gate through the weekly digest,
// the reader that did not have it: a closed posting and a terminal stage are excluded,
// while an application whose posting was deleted is still waiting on an employer.
func TestSilentCandidatesShareTheAwaitsReplyGate(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	uid := testdb.VerifiedUser(t, pool, "shared-gate@example.test")
	q := New(pool)
	applied := time.Now().Add(-40 * 24 * time.Hour).UTC().Truncate(time.Second)

	open := insertJob(t, pool, "gate-open")
	closed := insertJob(t, pool, "gate-closed")
	rejected := insertJob(t, pool, "gate-rejected")
	orphan := insertJob(t, pool, "gate-orphan")
	savedOnly := insertJob(t, pool, "gate-saved")
	for _, jid := range []int64{open, closed, rejected, orphan} {
		applyAt(t, q, uid, jid, applied)
	}

	if _, err := pool.Exec(ctx, `UPDATE jobs SET closed_at = now() WHERE id = $1`, closed); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE applications SET stage = 'rejected' WHERE user_id = $1 AND job_id = $2`, uid, rejected); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_jobs (user_id, job_id, saved_at) VALUES ($1, $2, now())`, uid, savedOnly); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM jobs WHERE id = $1`, orphan); err != nil {
		t.Fatal(err)
	}

	rows, err := q.ListApplicationDigestSilentCandidates(ctx, uid)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var slugs []string
	for _, r := range rows {
		slugs = append(slugs, r.JobSlug)
	}
	// The orphan carries '' for its slug, which is what makes the mail link it by application.
	if len(slugs) != 2 || slugs[0] != "job-gate-open" || slugs[1] != "" {
		t.Errorf("silent candidates = %v, want [job-gate-open, \"\"] — the closed posting, the rejected stage and the saved-only job are excluded, the orphan is not", slugs)
	}
}

// TestLastActivityIsNullOnceProgressIsCleared pins the CASE around the GREATEST. GREATEST
// returns NULL only when every argument is, so a row with applied_at unset that still has
// mail or an employer move would otherwise report a clock. ClearJobProgress produces
// exactly that row: a tracked job whose progress the candidate reset, leaving the mail and
// the employer's move behind. Such a row is not an application and waits on nobody — on the
// board, and in the nudge's re-check before send.
func TestLastActivityIsNullOnceProgressIsCleared(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	uid := testdb.VerifiedUser(t, pool, "shared-clock-cleared@example.test")
	q := New(pool)
	applied := time.Now().Add(-40 * 24 * time.Hour).UTC().Truncate(time.Second)

	cleared := insertJob(t, pool, "shared-clock-cleared")
	applyAt(t, q, uid, cleared, applied)
	appID := applicationID(t, pool, uid, cleared)
	move := applied.Add(10 * 24 * time.Hour)
	insertStageSet(t, pool, uid, appID, cleared, "employer", move)
	seedMail(t, pool, uid, mail{ExternalID: "cleared-reply", At: applied.Add(5 * 24 * time.Hour), JobID: cleared})

	if got := readLastActivity(t, pool, appID); !got.Valid || !got.Time.Equal(move) {
		t.Fatalf("last_activity_at = %v while applied, want the employer's move %v", got, move)
	}

	if _, err := q.ClearJobProgress(ctx, ClearJobProgressParams{UserID: uid, JobID: cleared}); err != nil {
		t.Fatalf("clear progress: %v", err)
	}
	var stillApplied bool
	if err := pool.QueryRow(ctx, `SELECT applied_at IS NOT NULL FROM applications WHERE id = $1`, appID).Scan(&stillApplied); err != nil || stillApplied {
		t.Fatalf("applied_at after clear = %v err=%v, want NULL — the fixture no longer exercises the CASE", stillApplied, err)
	}
	if got := readLastActivity(t, pool, appID); got.Valid {
		t.Errorf("last_activity_at = %v after the progress was cleared, want NULL — the row is no longer an application", got)
	}

	// The nudge's re-check before send reads the same clock, so a follow-up recorded while
	// the application was applied must not see the old employer move keep it alive.
	if _, err := q.RecordNudge(ctx, RecordNudgeParams{UserID: uid, JobID: cleared, Kind: "follow_up", EpisodeKey: pgtype.Timestamptz{Time: move, Valid: true}}); err != nil {
		t.Fatalf("record nudge: %v", err)
	}
	var nudgeID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM application_nudges WHERE user_id = $1 AND job_id = $2`, uid, cleared).Scan(&nudgeID); err != nil {
		t.Fatalf("nudge id: %v", err)
	}
	info, err := q.GetNudgeForDelivery(ctx, nudgeID)
	if err != nil {
		t.Fatalf("get nudge for delivery: %v", err)
	}
	if info.LastActivityAt.Valid {
		t.Errorf("GetNudgeForDelivery last_activity_at = %v after the progress was cleared, want NULL", info.LastActivityAt)
	}
	if !info.ApplicationExists {
		t.Errorf("application_exists = false; the row still exists and the worker must not read it as untracked")
	}
}
