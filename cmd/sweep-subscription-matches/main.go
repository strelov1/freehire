// Command sweep-subscription-matches deletes the alert ledger rows (subscription_matches) of
// postings that left the listing at least MATCH_SWEEP_GRACE_DAYS ago and have not come back.
// The ledger keeps a row for every (subscription, job) the matcher ever recorded, so a
// re-scan cannot alert about the same posting twice. A posting that is closed, a duplicate or
// private can no longer be matched, so its rows only take space, and nothing else removes
// them. The departures come from job_changes, read after a cursor kept in
// job_change_cursors, so a run's work follows the closings since the last run rather than
// the size of the ledger. See docs/agents/notifications/ledger.md.
//
// Runs every few minutes on a timer. One run deletes at most MATCH_SWEEP_MAX_ROWS rows
// (default 100000) and stops after five minutes, in statements of at most 5000 rows that
// each commit their own progress, so a run that stops early or is killed loses nothing.
//
// Needs DATABASE_URL. MATCH_SWEEP_GRACE_DAYS (default 7, at least 4: notify's freshness
// window and a day) is read through the strict worker reader, so a set but unreadable or
// out-of-range value fails the run instead of quietly falling back; a typo in
// MATCH_SWEEP_MAX_ROWS keeps the default, like other per-run bounds.
package main

import (
	"context"
	"log"
	"math"
	"time"

	"github.com/strelov1/freehire/internal/engage/notify"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// runBudget bounds one run, the statement in flight included. The timer fires more often
// than a full run lasts only while the first backlog drains; after that a run takes seconds.
const runBudget = 5 * time.Minute

const secondsPerDay = 24 * 60 * 60

func main() { worker.Main(run) }

func run() int {
	days, err := worker.EnvInt32("MATCH_SWEEP_GRACE_DAYS", 7)
	if err != nil {
		log.Printf("sweep-subscription-matches: %v", err)
		return 1
	}
	// Checked before the multiplication, which would wrap a large day count into a short
	// grace and delete early.
	if days <= 0 || days > math.MaxInt32/secondsPerDay {
		log.Printf("sweep-subscription-matches: MATCH_SWEEP_GRACE_DAYS=%d must be positive and at most %d", days, math.MaxInt32/secondsPerDay)
		return 1
	}
	maxRows := worker.EnvInt32OrDefault("MATCH_SWEEP_MAX_ROWS", 100000)

	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()

	st, err := notify.SweepUnlistedMatches(ctx, db.New(pool), notify.SweepConfig{
		Grace:       time.Duration(days) * 24 * time.Hour,
		MaxRows:     int(maxRows),
		MaxDuration: runBudget,
	})
	log.Printf("sweep-subscription-matches: deleted=%d jobs=%d statements=%d caught_up=%t held=%t cursor=%d orphans=%d grace=%dd",
		st.Deleted, st.Jobs, st.Statements, st.CaughtUp, st.Held, st.Cursor, st.Orphans, days)
	if err != nil {
		log.Printf("sweep-subscription-matches: %v", err)
		return 1
	}
	return 0
}
