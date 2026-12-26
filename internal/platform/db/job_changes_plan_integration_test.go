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
		sixHours = int(6 * time.Hour / every) // entries in the hours that are read
	)
	// One entry every ten seconds, each from its own transaction. Their ids are below every real one, so
	// the bound of the transactions in flight decides nothing.
	newest := time.Now().UTC().Truncate(time.Second)
	recorded := func(n int) time.Time { return newest.Add(-time.Duration(entries-n) * every) }
	if _, err := pool.Exec(ctx, `INSERT INTO job_changes (job_id, kind, at, xid)
		SELECT n, 'opened', $1::timestamptz - make_interval(secs => ($2::int - n) * $3::int), n - $2::int
		FROM generate_series(1, $2::int) n`, newest, entries, int(every/time.Second)); err != nil {
		t.Fatalf("load: %v", err)
	}
	// And a day before them, two in the wrong order: the second transaction is the older one.
	pair, younger, older := recorded(1).Add(-24*time.Hour), int64(-2*entries), int64(-2*entries-1)
	if _, err := pool.Exec(ctx, `INSERT INTO job_changes (job_id, kind, at, xid)
		VALUES (1, 'opened', $1, $2), (2, 'closed', $1::timestamptz + interval '2 minutes', $3)`, pair, younger, older); err != nil {
		t.Fatalf("load the pair: %v", err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE job_changes`); err != nil {
		t.Fatalf("analyze: %v", err)
	}

	for name, tc := range map[string]struct {
		since time.Time
		start int64
		read  int // entries that may be read to find it, besides the one that opens the six hours
	}{
		"hours back": {recorded(entries - 999), -999, 1000},
		"days back":  {recorded(1000), 1000 - entries, sixHours},
		// Six hours from `since` end between the two.
		"after a quiet spell": {pair.Add(-6*time.Hour + time.Minute), older, 2},
	} {
		since := pgtype.Timestamptz{Time: tc.since, Valid: true}
		if read, plan := explainRowsRead(t, pool, "job_changes", jobChangesStartXID, since); read > float64(tc.read+1) {
			t.Errorf("%s: read %.0f log entries, want at most %d; plan: %s", name, read, tc.read+1, plan)
		}
		if start, err := New(pool).JobChangesStartXID(ctx, since); err != nil || start != tc.start {
			t.Errorf("%s: starts at %d (%v), want %d", name, start, err, tc.start)
		}
	}
}
