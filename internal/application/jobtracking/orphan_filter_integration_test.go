//go:build integration

// Integration test: orphaned applications (posting deleted) follow the same per-tab rules
// as posting-backed rows in the tracked-jobs list and its counts.
// Run with: go test -tags=integration ./internal/application/jobtracking/ -run OrphanFilter
package jobtracking_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/application/appevent"
	"github.com/strelov1/freehire/internal/application/jobtracking"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func seedUserAndJob(t *testing.T, pool *pgxpool.Pool, email, slug string) (userID, jobID int64) {
	t.Helper()
	ctx := context.Background()
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
		VALUES ('t', $1, '', 'Site Reliability Engineer', 'Acme', 'acme', $1) RETURNING id`, slug).Scan(&jobID); err != nil {
		t.Fatalf("seed job: %v", err)
	}
	return userID, jobID
}

// orphanOf deletes the posting and returns the id of the application it leaves behind.
func orphanOf(t *testing.T, pool *pgxpool.Pool, userID, jobID int64) int64 {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DELETE FROM jobs WHERE id = $1`, jobID); err != nil {
		t.Fatalf("delete job: %v", err)
	}
	var appID int64
	if err := pool.QueryRow(ctx,
		`SELECT id FROM applications WHERE user_id = $1 AND job_id IS NULL`, userID).Scan(&appID); err != nil {
		t.Fatalf("read orphaned application: %v", err)
	}
	return appID
}

func TestOrphanFilterClearedOrphan(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Pool(t)
	svc := jobtracking.New(jobtracking.NewQueriesRepository(db.New(pool), pool))

	userID, jobID := seedUserAndJob(t, pool, "orphan-cleared@example.test", "acme-sre")
	if _, err := svc.MarkApplied(ctx, userID, "acme-sre", appevent.SourceUser); err != nil {
		t.Fatalf("MarkApplied: %v", err)
	}
	appID := orphanOf(t, pool, userID, jobID)
	if _, err := svc.ClearApplicationProgress(ctx, userID, appID); err != nil {
		t.Fatalf("ClearApplicationProgress: %v", err)
	}

	for _, tc := range []struct {
		filter    string
		wantItems int
	}{
		{"applied", 0},
		{"board", 0},
		{"all", 1},
	} {
		got, err := svc.ListTracked(ctx, userID, tc.filter, jobtracking.CardCompact, 50, 0)
		if err != nil {
			t.Fatalf("ListTracked(%s): %v", tc.filter, err)
		}
		if len(got.Items) != tc.wantItems || got.Total() != int64(tc.wantItems) {
			t.Errorf("filter=%s: %d items, total %d; want %d and %d", tc.filter, len(got.Items), got.Total(), tc.wantItems, tc.wantItems)
		}
		if c := got.Counts; c.All != 1 || c.Applied != 0 || c.Board != 0 {
			t.Errorf("filter=%s: counts all=%d applied=%d board=%d; want 1, 0, 0", tc.filter, c.All, c.Applied, c.Board)
		}
	}
}

func TestOrphanFilterStageOnlyOrphan(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Pool(t)
	svc := jobtracking.New(jobtracking.NewQueriesRepository(db.New(pool), pool))

	userID, jobID := seedUserAndJob(t, pool, "orphan-staged@example.test", "acme-prep")
	stage := "preparing"
	if _, err := svc.Track(ctx, userID, "acme-prep", &stage, nil, appevent.SourceUser); err != nil {
		t.Fatalf("Track: %v", err)
	}
	orphanOf(t, pool, userID, jobID)

	applied, err := svc.ListTracked(ctx, userID, "applied", jobtracking.CardCompact, 50, 0)
	if err != nil {
		t.Fatalf("ListTracked(applied): %v", err)
	}
	if len(applied.Items) != 0 || applied.Total() != 0 {
		t.Errorf("applied: %d items, total %d; want 0 and 0 (never applied)", len(applied.Items), applied.Total())
	}

	board, err := svc.ListTracked(ctx, userID, "board", jobtracking.CardCompact, 50, 0)
	if err != nil {
		t.Fatalf("ListTracked(board): %v", err)
	}
	if len(board.Items) != 1 || board.Total() != 1 || board.Counts.Board != 1 {
		t.Errorf("board: %d items, total %d, counts.board %d; want 1, 1, 1", len(board.Items), board.Total(), board.Counts.Board)
	}
	if board.Counts.Applied != 0 {
		t.Errorf("counts.applied = %d, want 0", board.Counts.Applied)
	}
}
