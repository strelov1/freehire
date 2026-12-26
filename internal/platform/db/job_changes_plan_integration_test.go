//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// GET /jobs/changes?since= starts at the lowest xid among the entries recorded at or after `since`. A
// plain min(xid) made the planner walk job_changes_xid_id_idx from the first entry ever, throwing away
// the whole log before `since`: 20 s and more on prod, so the request answered 500 (2026-12-26, 20M
// entries). This test pins that the statement reads only the entries after `since`. It asserts rows,
// never time, and sets no planner setting.
const (
	changesPlanEntries = 20000
	changesPlanRecent  = 1000 // entries at or after `since`
)

func TestJobChangesStartReadsOnlyTheEntriesAfterSince(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()

	// One entry a second, each from its own transaction.
	newest := time.Now().UTC().Truncate(time.Second)
	if _, err := pool.Exec(ctx, `INSERT INTO job_changes (job_id, kind, at, xid)
		SELECT n, 'opened', $1::timestamptz - make_interval(secs => $2::int - n), n
		FROM generate_series(1, $2::int) n`, newest, changesPlanEntries); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE job_changes`); err != nil {
		t.Fatalf("analyze: %v", err)
	}

	since := pgtype.Timestamptz{Time: newest.Add(-(changesPlanRecent - 1) * time.Second), Valid: true}
	read, plan := explainRowsRead(t, pool, "job_changes", jobChangesStartXID, since)
	if read > changesPlanRecent {
		t.Errorf("read %.0f log entries to find where the last %d begin; plan: %s", read, changesPlanRecent, plan)
	}
}
