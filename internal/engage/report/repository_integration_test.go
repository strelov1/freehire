//go:build integration

// Integration test for the report status round trip: a filed report reads back pending on
// every read path, and a decision reads back as its typed status.
// Run with: go test -tags=integration ./internal/engage/report/
package report_test

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/engage/report"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestReportStatuses_RoundTrip(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	repo := report.NewQueriesRepository(db.New(pool))

	var reporter, moderator, jobID int64
	for email, id := range map[string]*int64{"r@example.test": &reporter, "m@example.test": &moderator} {
		if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(id); err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
		VALUES ('greenhouse', 'acme-1', '', 'Engineer', 'acme', 'acme', 'acme-1') RETURNING id`).Scan(&jobID); err != nil {
		t.Fatalf("seed job: %v", err)
	}

	filed, err := repo.Create(ctx, reporter, jobID, "spam", "", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if filed.Status != report.StatusPending {
		t.Errorf("filed status = %q, want %q", filed.Status, report.StatusPending)
	}
	got, err := repo.Get(ctx, filed.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != report.StatusPending {
		t.Errorf("read status = %q, want %q", got.Status, report.StatusPending)
	}
	queue, err := repo.ListPending(ctx)
	if err != nil {
		t.Fatalf("ListPending: %v", err)
	}
	if len(queue) != 1 || queue[0].Status != report.StatusPending {
		t.Errorf("queue = %+v, want the one pending report", queue)
	}

	dismissed, err := repo.MarkDismissed(ctx, filed.ID, moderator, "not spam")
	if err != nil {
		t.Fatalf("MarkDismissed: %v", err)
	}
	if dismissed.Status != report.StatusDismissed {
		t.Errorf("dismissed status = %q, want %q", dismissed.Status, report.StatusDismissed)
	}
}
