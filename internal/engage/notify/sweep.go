package notify

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

// The two bounds of one SweepUnlistedJobMatches statement: the job_changes entries it reads
// and the ledger rows it deletes. Both keep each statement short, so the sweep never holds
// many row locks at once and writes its WAL in small steps.
const (
	sweepScanEntries   = 1000
	sweepStatementRows = 5000
)

// sweepGraceMargin is how far past notify's freshness window the grace must reach. The last
// claim of a departed posting's match can come a freshness window after it left (a
// duplicate is not expired on departure), so the margin is what a send that outlives its
// lease has to finish and stamp its row, notified or failed, before the row can go. A notify
// pass lasts hours at most.
const sweepGraceMargin = 24 * time.Hour

// SweepStore is what the ledger sweep needs: its statement, and the cleanup of the delivery
// times it kept for subscriptions deleted since.
type SweepStore interface {
	SweepUnlistedJobMatches(ctx context.Context, arg db.SweepUnlistedJobMatchesParams) (db.SweepUnlistedJobMatchesRow, error)
	DeleteOrphanSweptDeliveries(ctx context.Context, maxRows int32) (int64, error)
}

// SweepConfig bounds one run of the ledger sweep.
type SweepConfig struct {
	// Grace is how long a posting must have been out of the listing before its rows go. It
	// is at least notify's FreshnessWindow plus sweepGraceMargin, so every match of the
	// posting that was never delivered has expired, and every send of one has finished, by
	// then: the sweep removes only history.
	Grace time.Duration
	// MaxRows caps the rows one run deletes, ledger rows and the kept delivery times of
	// deleted subscriptions together, which is what bounds the WAL a run writes.
	MaxRows int
	// MaxDuration ends a run once it has run this long: no statement starts after it, and
	// one still running is cancelled (its work rolls back; the next run redoes it).
	MaxDuration time.Duration
}

// SweepStats reports one run of the ledger sweep.
type SweepStats struct {
	Statements int
	Jobs       int64
	Deleted    int64
	// CaughtUp is true when the run reached the grace boundary or the end of the log with
	// every row behind it gone, rather than stopping on its budget.
	CaughtUp bool
	// Held is true when the run stopped at a row still leased to a send; the cursor waits
	// in front of it and a later run deletes it once the lease is over.
	Held bool
	// Cursor is the job_changes id the sweep has finished up to.
	Cursor int64
	// Orphans counts the kept delivery times of deleted subscriptions the run removed; they
	// count against the run's row cap along with Deleted.
	Orphans int64
}

// SweepUnlistedMatches deletes the ledger rows of postings that left the listing at least
// cfg.Grace ago and have not come back (SweepUnlistedJobMatches), one short statement at a
// time, until it catches up or spends its budget. Each statement commits its own progress,
// so a run stopped anywhere loses nothing and the next one resumes at the cursor.
//
// A row still leased to a send is left alone; the lease is DefaultConfig's, the one
// cmd/notify claims with.
func SweepUnlistedMatches(ctx context.Context, store SweepStore, cfg SweepConfig) (SweepStats, error) {
	var st SweepStats
	defaults := DefaultConfig()
	if minGrace := defaults.FreshnessWindow + sweepGraceMargin; cfg.Grace < minGrace || cfg.Grace/time.Second > math.MaxInt32 {
		return st, fmt.Errorf("grace must be between %v (notify's freshness window and a day) and %d seconds, got %v",
			minGrace, math.MaxInt32, cfg.Grace)
	}
	if cfg.MaxRows <= 0 {
		return st, fmt.Errorf("max rows must be positive, got %d", cfg.MaxRows)
	}
	// One deadline bounds the run, every statement in flight included: a delete waiting on a
	// row lock must not carry the run past its budget.
	runCtx, cancel := context.WithTimeout(ctx, cfg.MaxDuration)
	defer cancel()
	// A statement cut by the run's own deadline is a bounded stop, not a failure; a
	// cancellation from outside stays an error.
	cutByDeadline := func() bool { return ctx.Err() == nil && runCtx.Err() != nil }
	// First the delivery times kept for subscriptions deleted since the last run: deleting an
	// alert or an account relies on this to remove them (migration 0354 has no foreign key).
	// They spend the run's row budget like the ledger rows; what is left of it goes to the sweep.
	for st.Orphans < int64(cfg.MaxRows) {
		limit := int32(min(sweepStatementRows, int64(cfg.MaxRows)-st.Orphans)) //nolint:gosec // at most sweepStatementRows
		n, err := store.DeleteOrphanSweptDeliveries(runCtx, limit)
		if err != nil {
			if cutByDeadline() {
				return st, nil
			}
			return st, err
		}
		st.Orphans += n
		if n < int64(limit) {
			break
		}
	}
	arg := db.SweepUnlistedJobMatchesParams{
		ScanEntries:  sweepScanEntries,
		GraceSeconds: int32(cfg.Grace / time.Second), //nolint:gosec // range checked above
		LeaseSeconds: defaults.LeaseSeconds,
	}
	for st.Orphans+st.Deleted < int64(cfg.MaxRows) && runCtx.Err() == nil {
		arg.MaxRows = int32(min(sweepStatementRows, int64(cfg.MaxRows)-st.Orphans-st.Deleted)) //nolint:gosec // at most sweepStatementRows
		res, err := store.SweepUnlistedJobMatches(runCtx, arg)
		if err != nil {
			if cutByDeadline() {
				return st, nil
			}
			return st, err
		}
		st.Statements++
		st.Jobs += res.Jobs
		st.Deleted += res.Deleted
		st.Cursor = res.AfterID
		switch {
		case res.Held:
			st.Held = true
			return st, nil
		case res.FullBatch:
			// The window's postings may have more rows: the next statement reads it again.
		case res.Ripe < sweepScanEntries:
			st.CaughtUp = true
			return st, nil
		}
	}
	// Out of rows or out of time; a cancellation from outside is still an error.
	return st, ctx.Err()
}
