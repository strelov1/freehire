//go:build integration

// Integration tests for one pass serving everybody who is due, over the real claim. Run with:
// go test -tags=integration ./internal/engage/notify/
package notify

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// Eight people through claims of one subscription each: past the fifth execution on a connection
// Postgres may plan the claim without its parameter values, which one claim a pass never reached.
func TestRunnerServesEveryDuePersonInOnePass(t *testing.T) {
	pool := testdb.Pool(t)
	queries := db.New(pool)
	want := map[int64]int{}
	for i := range 8 {
		name := "serve-due-" + strconv.Itoa(i)
		userID := insertNotifyIntegrationUser(t, pool, name+"@example.test")
		alerts := 1 + i%2
		for a := range alerts {
			slug := name + "-" + strconv.Itoa(a)
			subID := insertNotifySubscription(t, pool, userID, insertNotifySavedSearch(t, pool, userID, slug, "q="+slug), ChannelEmail)
			insertNotifyPendingMatch(t, pool, subID, insertNotifyJob(t, pool, slug, "Engineer", slug))
		}
		want[userID] = alerts
	}

	notifier := &fakeNotifier{}
	cfg := DefaultConfig()
	cfg.SnapshotCap, cfg.ClaimBatch = 2, 2
	stats, err := New(queries, &fakeSearcher{}, notifier, cfg).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]int{}
	for _, m := range notifier.messages {
		if got[m.UserID] != 0 {
			t.Errorf("user %d got a second message", m.UserID)
		}
		got[m.UserID] = len(m.Digests)
	}
	for userID, alerts := range want {
		if got[userID] != alerts {
			t.Errorf("user %d got %d digests, want %d", userID, got[userID], alerts)
		}
	}
	if stats.Delivered != len(want) {
		t.Errorf("delivered = %d, want %d", stats.Delivered, len(want))
	}
}

// Whoever turned job alert emails off is not waiting for one. Counted as deliverable, their
// matches held the age the alert reads at the 72-hour freshness window.
func TestBacklogMetricLeavesOutEmailsTurnedOff(t *testing.T) {
	pool := testdb.Pool(t)
	queries := db.New(pool)
	ctx := context.Background()
	userID := insertNotifyIntegrationUser(t, pool, "emails-off@example.test")
	subID := insertNotifySubscription(t, pool, userID, insertNotifySavedSearch(t, pool, userID, "Go", "q=go"), ChannelEmail)
	insertNotifyPendingMatch(t, pool, subID, insertNotifyJob(t, pool, "emails-off", "Engineer", "emails-off"))

	var got []bool
	for _, enabled := range []bool{true, false} {
		if _, err := pool.Exec(ctx, `UPDATE notification_settings SET alerts_email_enabled = $2 WHERE user_id = $1`, userID, enabled); err != nil {
			t.Fatal(err)
		}
		rows, err := queries.NotifyBacklogMetrics(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 {
			t.Fatalf("rows = %+v, want the one pending subscription", rows)
		}
		got = append(got, rows[0].Deliverable)
	}
	if want := []bool{true, false}; !slices.Equal(got, want) {
		t.Errorf("deliverable with emails on and off = %v, want %v", got, want)
	}
}
