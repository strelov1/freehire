//go:build integration

// Integration tests for the ledger sweep: which rows SweepUnlistedJobMatches deletes and how
// its cursor moves. The rules live in SQL (job_changes, the jobs row, the claim's lease), so
// only a real Postgres proves them. Run with:
// go test -tags=integration ./internal/engage/notify/
package notify

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

const sweepTestGrace = 7 * 24 * 3600

// sweepOnce runs one SweepUnlistedJobMatches statement with a seven-day grace.
func sweepOnce(t *testing.T, q *db.Queries, maxRows int32) db.SweepUnlistedJobMatchesRow {
	t.Helper()
	res, err := q.SweepUnlistedJobMatches(context.Background(), db.SweepUnlistedJobMatchesParams{
		ScanEntries:  1000,
		GraceSeconds: sweepTestGrace,
		LeaseSeconds: 600,
		MaxRows:      maxRows,
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	return res
}

// execSweepSQL runs one statement in its own transaction. Each listing change has to commit
// on its own: job_changes drops an entry that the same transaction reverses.
func execSweepSQL(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// backdateLatestChange moves the job's newest job_changes entry to ago in the past, so a
// test can stand a change on either side of the grace period.
func backdateLatestChange(t *testing.T, pool *pgxpool.Pool, jobID int64, ago time.Duration) {
	t.Helper()
	execSweepSQL(t, pool, `UPDATE job_changes SET at = now() - make_interval(secs => $2)
		WHERE id = (SELECT max(id) FROM job_changes WHERE job_id = $1)`, jobID, ago.Seconds())
}

// closeSweepJob closes a job and dates the closing ago in the past.
func closeSweepJob(t *testing.T, pool *pgxpool.Pool, jobID int64, ago time.Duration) {
	t.Helper()
	execSweepSQL(t, pool, `UPDATE jobs SET closed_at = now(), closed_reason = 'unseen' WHERE id = $1`, jobID)
	backdateLatestChange(t, pool, jobID, ago)
}

// insertSweepMatch records a match in one of the ledger's states.
func insertSweepMatch(t *testing.T, pool *pgxpool.Pool, subscriptionID, jobID int64, state string) {
	t.Helper()
	set := map[string]string{
		"notified": "notified_at = now() - interval '9 days', claimed_at = now() - interval '9 days'",
		"expired":  "expired_at = now() - interval '9 days'",
		"leased":   "claimed_at = now()",
	}[state]
	if set == "" {
		t.Fatalf("unknown match state %q", state)
	}
	insertNotifyPendingMatch(t, pool, subscriptionID, jobID)
	execSweepSQL(t, pool, `UPDATE subscription_matches SET `+set+` WHERE subscription_id = $1 AND job_id = $2`,
		subscriptionID, jobID)
}

func ledgerRows(t *testing.T, pool *pgxpool.Pool, jobID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM subscription_matches WHERE job_id = $1`, jobID).Scan(&n); err != nil {
		t.Fatalf("count ledger rows: %v", err)
	}
	return n
}

func latestChangeID(t *testing.T, pool *pgxpool.Pool, jobID int64) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`SELECT max(id) FROM job_changes WHERE job_id = $1`, jobID).Scan(&id); err != nil {
		t.Fatalf("latest change: %v", err)
	}
	return id
}

// Only postings out of the listing for the whole grace period lose their rows: closed or
// turned into a duplicate ten days ago. A posting that came back keeps them, and so do one
// that left two days ago, an open one, and a row leased to an in-flight send. A second
// statement finds nothing new past the grace period and leaves the cursor where it was.
func TestSweepDeletesOnlyRowsOfPostingsGonePastTheGrace(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	user := insertNotifyIntegrationUser(t, pool, "sweep@example.test")
	search := insertNotifySavedSearch(t, pool, user, "go", "q=go")
	subA := insertNotifySubscription(t, pool, user, search, ChannelEmail)
	subB := insertNotifySubscription(t, pool, user, search, ChannelTelegram)

	jobs := map[string]int64{}
	for _, name := range []string{"closed", "duplicate", "owner", "reopened", "leased", "recent", "open"} {
		jobs[name] = insertNotifyJob(t, pool, "sweep-"+name, name, "sweep-"+name)
		backdateLatestChange(t, pool, jobs[name], 20*24*time.Hour)
	}
	// In time order, so job_changes ids follow the dates as they do on prod.
	closeSweepJob(t, pool, jobs["closed"], 10*24*time.Hour)
	execSweepSQL(t, pool, `UPDATE jobs SET duplicate_of_role = $2 WHERE id = $1`, jobs["duplicate"], jobs["owner"])
	backdateLatestChange(t, pool, jobs["duplicate"], 10*24*time.Hour)
	closeSweepJob(t, pool, jobs["reopened"], 10*24*time.Hour)
	closeSweepJob(t, pool, jobs["leased"], 10*24*time.Hour)
	execSweepSQL(t, pool, `UPDATE jobs SET closed_at = NULL, closed_reason = '' WHERE id = $1`, jobs["reopened"])
	backdateLatestChange(t, pool, jobs["reopened"], 9*24*time.Hour)
	closeSweepJob(t, pool, jobs["recent"], 2*24*time.Hour)

	for _, id := range jobs {
		insertSweepMatch(t, pool, subA, id, "notified")
		if id == jobs["leased"] {
			insertSweepMatch(t, pool, subB, id, "leased")
			continue
		}
		insertSweepMatch(t, pool, subB, id, "expired")
	}

	res := sweepOnce(t, q, 1000)
	if res.Jobs != 3 || res.Deleted != 5 || !res.Advanced {
		t.Fatalf("first statement = %+v, want 3 jobs, 5 rows deleted and the cursor moved", res)
	}
	if want := latestChangeID(t, pool, jobs["reopened"]); res.AfterID != want {
		t.Errorf("cursor = %d, want the last entry past the grace (%d)", res.AfterID, want)
	}
	want := map[string]int{"closed": 0, "duplicate": 0, "owner": 2, "reopened": 2, "leased": 1, "recent": 2, "open": 2}
	for name, n := range want {
		if got := ledgerRows(t, pool, jobs[name]); got != n {
			t.Errorf("%s: %d ledger rows, want %d", name, got, n)
		}
	}

	again := sweepOnce(t, q, 1000)
	if again.Ripe != 0 || again.Deleted != 0 || again.Advanced || again.AfterID != res.AfterID {
		t.Errorf("second statement = %+v, want nothing ripe and the cursor kept at %d", again, res.AfterID)
	}
}

// A posting with more rows than one statement may delete keeps the cursor in place until
// the last of them is gone, so no row is left behind a cursor that moved on.
func TestSweepDrainsAPostingBeforeMovingTheCursor(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	job := insertNotifyJob(t, pool, "sweep-big", "big", "sweep-big")
	backdateLatestChange(t, pool, job, 20*24*time.Hour)
	closeSweepJob(t, pool, job, 10*24*time.Hour)
	for _, email := range []string{"a@example.test", "b@example.test", "c@example.test"} {
		user := insertNotifyIntegrationUser(t, pool, email)
		sub := insertNotifySubscription(t, pool, user, insertNotifySavedSearch(t, pool, user, "go", "q=go"), ChannelEmail)
		insertSweepMatch(t, pool, sub, job, "notified")
	}

	first := sweepOnce(t, q, 2)
	if first.Deleted != 2 || first.Advanced || first.AfterID != 0 {
		t.Fatalf("first statement = %+v, want 2 deleted and the cursor not moved", first)
	}
	second := sweepOnce(t, q, 2)
	if second.Deleted != 1 || !second.Advanced || second.AfterID != latestChangeID(t, pool, job) {
		t.Fatalf("second statement = %+v, want the last row deleted and the cursor moved", second)
	}
	if n := ledgerRows(t, pool, job); n != 0 {
		t.Errorf("%d ledger rows left, want 0", n)
	}
}

// A subscription whose delivered matches were all swept still reports when it was last
// delivered, from last_digest_sent_at; one never delivered reads as never, with no pending.
func TestDeliveryStatsKeepTheLastSendAfterTheSweep(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	user := insertNotifyIntegrationUser(t, pool, "stats@example.test")
	search := insertNotifySavedSearch(t, pool, user, "go", "q=go")
	sent := insertNotifySubscription(t, pool, user, search, ChannelEmail)
	quiet := insertNotifySubscription(t, pool, user, search, ChannelTelegram)
	job := insertNotifyJob(t, pool, "sweep-stats", "stats", "sweep-stats")
	backdateLatestChange(t, pool, job, 20*24*time.Hour)
	closeSweepJob(t, pool, job, 10*24*time.Hour)
	insertSweepMatch(t, pool, sent, job, "notified")
	execSweepSQL(t, pool, `UPDATE subscriptions SET last_digest_sent_at = now() - interval '9 days' WHERE id = $1`, sent)

	if res := sweepOnce(t, q, 1000); res.Deleted != 1 {
		t.Fatalf("sweep = %+v, want the one row deleted", res)
	}
	stats, err := q.ListSubscriptionDeliveryStats(context.Background(), user)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	byID := map[int64]db.ListSubscriptionDeliveryStatsRow{}
	for _, s := range stats {
		byID[s.SubscriptionID] = s
	}
	if s := byID[sent]; !s.LastDeliveredAt.Valid || time.Since(s.LastDeliveredAt.Time) < 8*24*time.Hour || s.Pending != 0 {
		t.Errorf("delivered subscription = %+v, want the send nine days ago and nothing pending", s)
	}
	if s, ok := byID[quiet]; !ok || s.LastDeliveredAt.Valid || s.Pending != 0 {
		t.Errorf("quiet subscription = %+v (listed %t), want never delivered and nothing pending", s, ok)
	}
}
