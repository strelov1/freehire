//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// GET /jobs/changes?since= starts at the lowest xid among the entries recorded at or after `since`. A
// plain min(xid) made the planner walk job_changes_xid_id_idx from the first entry ever, and reading every
// entry after `since` takes as long when it is weeks back: 20 s and more on prod, so the request answered
// 500 (2026-12-26, 20M entries). This test pins how many entries the statement reads and where it starts.
// It asserts rows, never time, and sets no planner setting.
func TestJobChangesStartReadsOnlyTheFirstEntriesAfterSince(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()

	const (
		entries  = 20000
		every    = 10 * time.Second
		sixHours = int(6 * time.Hour / every) // entries in the hours that are read first
	)
	// One entry every ten seconds, each from its own transaction. Their ids are below every real one, so
	// the bound of the transactions in flight decides nothing.
	newest := time.Now().UTC().Truncate(time.Second)
	if _, err := pool.Exec(ctx, `INSERT INTO job_changes (job_id, kind, at, xid)
		SELECT n, 'opened', $1::timestamptz - make_interval(secs => ($2::int - n) * $3::int), n - $2::int
		FROM generate_series(1, $2::int) n`, newest, entries, int(every/time.Second)); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE job_changes`); err != nil {
		t.Fatalf("analyze: %v", err)
	}
	recorded := func(n int) time.Time { return newest.Add(-time.Duration(entries-n) * every) }

	for name, tc := range map[string]struct {
		since       time.Time
		first, read int // the entry the feed starts at, and how many may be read to find it
	}{
		"hours back":                     {recorded(entries - 999), entries - 999, 1000},
		"days back":                      {recorded(1000), 1000, sixHours},
		"nothing in the first six hours": {recorded(1).Add(-7 * time.Hour), 1, entries},
		"nothing recorded since":         {newest.Add(time.Hour), 0, 0},
	} {
		since := pgtype.Timestamptz{Time: tc.since, Valid: true}
		if read, plan := explainRowsRead(t, pool, "job_changes", jobChangesStartXID, since); read > float64(tc.read) {
			t.Errorf("%s: read %.0f log entries, want at most %d; plan: %s", name, read, tc.read, plan)
		}
		start, err := New(pool).JobChangesStartXID(ctx, since)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := int64(tc.first - entries); tc.first > 0 && start != want || tc.first == 0 && start <= 0 {
			t.Errorf("%s: starts at %d, want entry %d (%d)", name, start, tc.first, want)
		}
	}
}
