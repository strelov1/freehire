//go:build integration

// Integration test: the reply-rate benchmark subtracts from the public rollup only the
// caller's share that the rollup holds, so a private job the caller added does not
// distort the global figure.
// Run with: go test -tags=integration ./internal/application/jobtracking/ -run ReplyRateCounts
package jobtracking_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/application/jobtracking"
	"github.com/strelov1/freehire/internal/application/userjob"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// applyObservably seeds a user with a connected mailbox who applied to a new posting, and
// records an employer reply when answered is set. It returns the user id.
func applyObservably(t *testing.T, pool *pgxpool.Pool, q *db.Queries, userID int64, slug string, private, answered bool) int64 {
	t.Helper()
	ctx := context.Background()
	if userID == 0 {
		email := slug + "@example.test"
		if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(&userID); err != nil {
			t.Fatalf("seed user: %v", err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO gmail_connections (user_id, email, refresh_token_enc, status)
			VALUES ($1, $2, 'enc', 'connected')`, userID, email); err != nil {
			t.Fatalf("connect mailbox: %v", err)
		}
	}
	var jobID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO jobs (source, external_id, url, title, company_slug, public_slug, is_private, created_by)
		VALUES ('t', $1, '', 'Go Dev', 'replyco', $1, $2, CASE WHEN $2 THEN $3::bigint END) RETURNING id`,
		slug, private, userID).Scan(&jobID); err != nil {
		t.Fatalf("seed job: %v", err)
	}
	if _, err := q.MarkJobApplied(ctx, db.MarkJobAppliedParams{UserID: userID, JobID: jobID, EventSource: "user"}); err != nil {
		t.Fatalf("MarkJobApplied: %v", err)
	}
	if answered {
		var emailID int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO emails (user_id, external_id, source, job_id, application_id, received_at)
			VALUES ($1, $2, 'gmail', $3, (SELECT id FROM applications WHERE user_id = $1 AND job_id = $3), now())
			RETURNING id`, userID, slug+"-reply", jobID).Scan(&emailID); err != nil {
			t.Fatalf("seed reply: %v", err)
		}
		if err := q.RecordEmailApplicationEvent(ctx, db.RecordEmailApplicationEventParams{
			ID: emailID, UserID: userID, EventSource: "mail_gmail",
		}); err != nil {
			t.Fatalf("record reply: %v", err)
		}
	}
	return userID
}

func TestReplyRateCountsSubtractsOnlyThePublicShare(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Pool(t)
	q := db.New(pool)

	applyObservably(t, pool, q, 0, "reply-other-a", false, true)
	applyObservably(t, pool, q, 0, "reply-other-b", false, false)
	caller := applyObservably(t, pool, q, 0, "reply-caller-public", false, true)
	applyObservably(t, pool, q, caller, "reply-caller-private", true, false)

	rows, err := q.ComputeInsightsCompanyResponse(ctx)
	if err != nil {
		t.Fatalf("compute rollup: %v", err)
	}
	values := make([]db.CopyInsightsCompanyResponseParams, len(rows))
	for i, row := range rows {
		values[i] = db.CopyInsightsCompanyResponseParams{
			CompanySlug: row.CompanySlug, Applications: row.Applications, Answered: row.Answered,
			MedianReplyDays: pgtype.Float4{Float32: row.MedianReplyDays, Valid: row.MedianReplyDaysValid},
		}
	}
	if _, err := q.CopyInsightsCompanyResponse(ctx, values); err != nil {
		t.Fatalf("publish rollup: %v", err)
	}

	you, global, err := jobtracking.NewQueriesRepository(q, pool).ReplyRateCounts(ctx, caller)
	if err != nil {
		t.Fatalf("ReplyRateCounts: %v", err)
	}
	// The caller keeps both applications; the rollup (3 public, 2 answered) loses only the
	// caller's public one, leaving the other two users' 2 applications and 1 reply.
	if want := (userjob.ReplyRateSide{Applications: 2, Answered: 1}); you != want {
		t.Errorf("you = %+v, want %+v", you, want)
	}
	if want := (userjob.ReplyRateSide{Applications: 2, Answered: 1}); global != want {
		t.Errorf("global = %+v, want %+v — only the caller's public share may be subtracted", global, want)
	}
}
