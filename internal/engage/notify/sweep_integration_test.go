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

func sweepParams(maxRows int32) db.SweepUnlistedJobMatchesParams {
	return db.SweepUnlistedJobMatchesParams{
		ScanEntries:  1000,
		GraceSeconds: sweepTestGrace,
		LeaseSeconds: 600,
		MaxRows:      maxRows,
	}
}

// sweepOnce runs one SweepUnlistedJobMatches statement with a seven-day grace.
func sweepOnce(t *testing.T, q *db.Queries, maxRows int32) db.SweepUnlistedJobMatchesRow {
	t.Helper()
	res, err := q.SweepUnlistedJobMatches(context.Background(), sweepParams(maxRows))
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

// insertOldSweepJob inserts a job first listed 20 days ago.
func insertOldSweepJob(t *testing.T, pool *pgxpool.Pool, name string) int64 {
	t.Helper()
	id := insertNotifyJob(t, pool, "sweep-"+name, name, "sweep-"+name)
	backdateLatestChange(t, pool, id, 20*24*time.Hour)
	return id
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
		"failed":   "failed_at = now() - interval '9 days', attempts = 5, last_error = 'gone'",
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
// that left two days ago and an open one. A failed row stays as the dead-letter record. A
// row leased to a send stays and holds the cursor until the lease is over, when the next
// statement deletes it and moves on; after that nothing past the grace is left.
func TestSweepDeletesOnlyRowsOfPostingsGonePastTheGrace(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	user := insertNotifyIntegrationUser(t, pool, "sweep@example.test")
	search := insertNotifySavedSearch(t, pool, user, "go", "q=go")
	subA := insertNotifySubscription(t, pool, user, search, ChannelEmail)
	subB := insertNotifySubscription(t, pool, user, search, ChannelTelegram)
	subC := insertNotifySubscription(t, pool, user, search, ChannelPush)

	jobs := map[string]int64{}
	for _, name := range []string{"closed", "duplicate", "owner", "reopened", "leased", "recent", "open"} {
		jobs[name] = insertOldSweepJob(t, pool, name)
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

	for name, id := range jobs {
		insertSweepMatch(t, pool, subA, id, "notified")
		if name == "leased" {
			insertSweepMatch(t, pool, subB, id, "leased")
			continue
		}
		insertSweepMatch(t, pool, subB, id, "expired")
	}
	insertSweepMatch(t, pool, subC, jobs["closed"], "failed")

	first := sweepOnce(t, q, 1000)
	if first.Jobs != 3 || first.Deleted != 5 || !first.Held || first.FullBatch || first.AfterID != 0 {
		t.Fatalf("first statement = %+v, want 3 jobs, 5 rows deleted, held at cursor 0", first)
	}
	want := map[string]int{"closed": 1, "duplicate": 0, "owner": 2, "reopened": 2, "leased": 1, "recent": 2, "open": 2}
	for name, n := range want {
		if got := ledgerRows(t, pool, jobs[name]); got != n {
			t.Errorf("%s: %d ledger rows, want %d", name, got, n)
		}
	}

	// The send finishes: the row is history now.
	execSweepSQL(t, pool, `UPDATE subscription_matches SET notified_at = now() WHERE subscription_id = $1 AND job_id = $2`,
		subB, jobs["leased"])
	second := sweepOnce(t, q, 1000)
	if want := latestChangeID(t, pool, jobs["reopened"]); second.Deleted != 1 || second.Held || second.AfterID != want {
		t.Fatalf("second statement = %+v, want the finished row deleted and the cursor at %d", second, want)
	}
	if n := ledgerRows(t, pool, jobs["leased"]); n != 0 {
		t.Errorf("leased: %d ledger rows, want 0", n)
	}

	again := sweepOnce(t, q, 1000)
	if again.Ripe != 0 || again.Deleted != 0 || again.AfterID != second.AfterID {
		t.Errorf("third statement = %+v, want nothing ripe and the cursor kept at %d", again, second.AfterID)
	}
}

// A posting with more rows than one statement may read keeps the cursor in place until the
// last of them is gone, so no row is left behind a cursor that moved on.
func TestSweepDrainsAPostingBeforeMovingTheCursor(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	job := insertOldSweepJob(t, pool, "big")
	closeSweepJob(t, pool, job, 10*24*time.Hour)
	for _, email := range []string{"a@example.test", "b@example.test", "c@example.test"} {
		user := insertNotifyIntegrationUser(t, pool, email)
		sub := insertNotifySubscription(t, pool, user, insertNotifySavedSearch(t, pool, user, "go", "q=go"), ChannelEmail)
		insertSweepMatch(t, pool, sub, job, "notified")
	}

	first := sweepOnce(t, q, 2)
	if first.Deleted != 2 || !first.FullBatch || first.Held || first.AfterID != 0 {
		t.Fatalf("first statement = %+v, want 2 deleted, a full batch and the cursor not moved", first)
	}
	second := sweepOnce(t, q, 2)
	if second.Deleted != 1 || second.FullBatch || second.AfterID != latestChangeID(t, pool, job) {
		t.Fatalf("second statement = %+v, want the last row deleted and the cursor moved", second)
	}
	if n := ledgerRows(t, pool, job); n != 0 {
		t.Errorf("%d ledger rows left, want 0", n)
	}
}

// A send that claims a row after the statement read it, while the delete waits for the row,
// keeps the row: the delete checks the lease again on the row it would remove, reports the
// window held, and leaves the cursor where it was.
func TestSweepLeavesARowClaimedWhileItRuns(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()
	user := insertNotifyIntegrationUser(t, pool, "claimed@example.test")
	sub := insertNotifySubscription(t, pool, user, insertNotifySavedSearch(t, pool, user, "go", "q=go"), ChannelEmail)
	job := insertOldSweepJob(t, pool, "claimed")
	closeSweepJob(t, pool, job, 10*24*time.Hour)
	insertNotifyPendingMatch(t, pool, sub, job)

	claim, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = claim.Rollback(ctx) }()
	if _, err := claim.Exec(ctx, `UPDATE subscription_matches SET claimed_at = now() WHERE subscription_id = $1 AND job_id = $2`,
		sub, job); err != nil {
		t.Fatalf("claim: %v", err)
	}

	type result struct {
		row db.SweepUnlistedJobMatchesRow
		err error
	}
	done := make(chan result, 1)
	go func() {
		row, err := q.SweepUnlistedJobMatches(ctx, sweepParams(1000))
		done <- result{row, err}
	}()

	// The sweep's delete waits for the claim's row lock before the claim commits.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("pg_stat_activity: %v", err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sweep never waited for the claim's row lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := claim.Commit(ctx); err != nil {
		t.Fatalf("commit claim: %v", err)
	}

	res := <-done
	if res.err != nil {
		t.Fatalf("sweep: %v", res.err)
	}
	if res.row.Deleted != 0 || !res.row.Held || res.row.AfterID != 0 {
		t.Errorf("sweep = %+v, want nothing deleted, held at cursor 0", res.row)
	}
	if n := ledgerRows(t, pool, job); n != 1 {
		t.Errorf("%d ledger rows, want the claimed one kept", n)
	}
}

// Once the sweep has deleted every match a subscription was sent, the delivery stats still
// report when it last delivered: the sweep keeps the newest notified_at of the rows it
// deletes (subscription_swept_deliveries). That covers an instant send, which stamps nothing
// on the subscription, and a send recorded only in its ledger row. The kept time only moves
// forward, so an older send swept later does not replace it. A subscription with neither
// reads as never, with nothing pending.
func TestDeliveryStatsKeepTheLastSendAfterTheSweep(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()
	user := insertNotifyIntegrationUser(t, pool, "stats@example.test")
	execSweepSQL(t, pool, `UPDATE notification_settings SET digest_frequency = 'instant' WHERE user_id = $1`, user)
	instant := insertNotifyPushSubscription(t, pool, user, insertNotifySavedSearch(t, pool, user, "instant", "q=go"))
	insertNotifyPushToken(t, pool, user, "ExponentPushToken[stats]")
	search := insertNotifySavedSearch(t, pool, user, "older", "q=rust")
	older := insertNotifySubscription(t, pool, user, search, ChannelEmail)
	quiet := insertNotifySubscription(t, pool, user, search, ChannelTelegram)

	sent := insertOldSweepJob(t, pool, "stats-sent")
	insertNotifyPendingMatch(t, pool, instant, sent)
	transport := &fakePushIntegrationTransport{}
	runner := New(q, &fakeSearcher{}, Router[Message]{ChannelPush: NewPushNotifier(q, transport)}, DefaultConfig())
	if stats, err := runner.Run(ctx); err != nil || stats.Delivered != 1 {
		t.Fatalf("Run = %+v, %v; want the instant alert delivered", stats, err)
	}
	ninth := insertOldSweepJob(t, pool, "stats-ninth")
	insertSweepMatch(t, pool, older, ninth, "notified") // sent nine days ago

	closeSweepJob(t, pool, sent, 10*24*time.Hour)
	closeSweepJob(t, pool, ninth, 10*24*time.Hour)
	if res := sweepOnce(t, q, 1000); res.Deleted != 2 {
		t.Fatalf("sweep = %+v, want both delivered rows deleted", res)
	}

	earlier := insertOldSweepJob(t, pool, "stats-earlier")
	insertSweepMatch(t, pool, older, earlier, "notified")
	execSweepSQL(t, pool, `UPDATE subscription_matches SET notified_at = now() - interval '15 days'
		WHERE subscription_id = $1 AND job_id = $2`, older, earlier)
	closeSweepJob(t, pool, earlier, 10*24*time.Hour)
	if res := sweepOnce(t, q, 1000); res.Deleted != 1 {
		t.Fatalf("second sweep = %+v, want the earlier send's row deleted", res)
	}

	stats, err := q.ListSubscriptionDeliveryStats(ctx, user)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	byID := map[int64]db.ListSubscriptionDeliveryStatsRow{}
	for _, s := range stats {
		byID[s.SubscriptionID] = s
	}
	if s := byID[instant]; !s.LastDeliveredAt.Valid || time.Since(s.LastDeliveredAt.Time) > time.Hour || s.Pending != 0 {
		t.Errorf("instant subscription = %+v, want the send just now and nothing pending", s)
	}
	if s := byID[older]; !s.LastDeliveredAt.Valid || s.Pending != 0 ||
		time.Since(s.LastDeliveredAt.Time).Round(24*time.Hour) != 9*24*time.Hour {
		t.Errorf("older subscription = %+v, want the send nine days ago and nothing pending", s)
	}
	if s, ok := byID[quiet]; !ok || s.LastDeliveredAt.Valid || s.Pending != 0 {
		t.Errorf("quiet subscription = %+v (listed %t), want never delivered and nothing pending", s, ok)
	}
}

// The kept delivery time of a subscription deleted later goes on the next run: the table has
// no foreign key, so deleting an alert or an account relies on the sweep to remove it.
func TestSweepRemovesTheKeptTimeOfADeletedSubscription(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()
	user := insertNotifyIntegrationUser(t, pool, "orphan@example.test")
	search := insertNotifySavedSearch(t, pool, user, "go", "q=go")
	gone := insertNotifySubscription(t, pool, user, search, ChannelEmail)
	stays := insertNotifySubscription(t, pool, user, search, ChannelTelegram)
	job := insertOldSweepJob(t, pool, "orphan")
	insertSweepMatch(t, pool, gone, job, "notified")
	insertSweepMatch(t, pool, stays, job, "notified")
	closeSweepJob(t, pool, job, 10*24*time.Hour)

	cfg := SweepConfig{Grace: 7 * 24 * time.Hour, MaxRows: 1000, MaxDuration: time.Minute}
	if st, err := SweepUnlistedMatches(ctx, q, cfg); err != nil || st.Deleted != 2 || st.Orphans != 0 {
		t.Fatalf("first run = %+v, %v; want both rows deleted and nothing orphaned", st, err)
	}
	execSweepSQL(t, pool, `DELETE FROM subscriptions WHERE id = $1`, gone)
	if st, err := SweepUnlistedMatches(ctx, q, cfg); err != nil || st.Orphans != 1 {
		t.Fatalf("second run = %+v, %v; want the deleted subscription's kept time removed", st, err)
	}
	var left []int64
	rows, err := pool.Query(ctx, `SELECT subscription_id FROM subscription_swept_deliveries ORDER BY 1`)
	if err != nil {
		t.Fatalf("read kept times: %v", err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		left = append(left, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if len(left) != 1 || left[0] != stays {
		t.Errorf("kept times for %v, want only subscription %d", left, stays)
	}
}

// The orphan cleanup deletes at most the rows it is given, so a run's row cap holds for it too.
func TestDeleteOrphanSweptDeliveriesStopsAtItsLimit(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()
	// Ids no subscription has: the sequence's far end is never reached by a test database.
	execSweepSQL(t, pool, `INSERT INTO subscription_swept_deliveries (subscription_id, last_notified_at)
		SELECT -g, now() FROM generate_series(1, 3) g`)
	for _, want := range []int64{2, 1, 0} {
		got, err := q.DeleteOrphanSweptDeliveries(ctx, 2)
		if err != nil || got != want {
			t.Fatalf("cleanup with limit 2 = %d, %v; want %d", got, err, want)
		}
	}
}
