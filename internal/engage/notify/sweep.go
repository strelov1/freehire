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

// SweepStore is the one query the ledger sweep needs.
type SweepStore interface {
	SweepUnlistedJobMatches(ctx context.Context, arg db.SweepUnlistedJobMatchesParams) (db.SweepUnlistedJobMatchesRow, error)
}

// SweepConfig bounds one run of the ledger sweep.
type SweepConfig struct {
	// Grace is how long a posting must have been out of the listing before its rows go.
	Grace time.Duration
	// MaxRows caps the rows one run deletes, which is what bounds the WAL a run writes.
	MaxRows int
	// MaxDuration ends a run between two statements once it has run this long, so a run
	// over a long stretch of the log with nothing to delete still exits on its own.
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
	// Cursor is the job_changes id the sweep has finished up to.
	Cursor int64
}

// SweepUnlistedMatches deletes the ledger rows of postings that left the listing at least
// cfg.Grace ago and have not come back (SweepUnlistedJobMatches), one short statement at a
// time, until it catches up or spends its budget. Each statement commits its own progress,
// so a run stopped anywhere loses nothing and the next one resumes at the cursor.
//
// A row still leased to a send is left alone; the lease is DefaultConfig's, the one
// cmd/notify claims with.
func SweepUnlistedMatches(ctx context.Context, store SweepStore, cfg SweepConfig, now func() time.Time) (SweepStats, error) {
	var st SweepStats
	// A zero grace would delete the rows of a posting the moment it closes, before expiry
	// and before a reopen a few minutes later could bring it back.
	if cfg.Grace < time.Second || cfg.Grace/time.Second > math.MaxInt32 {
		return st, fmt.Errorf("grace must be between one second and %d seconds, got %v", math.MaxInt32, cfg.Grace)
	}
	if cfg.MaxRows <= 0 {
		return st, fmt.Errorf("max rows must be positive, got %d", cfg.MaxRows)
	}
	arg := db.SweepUnlistedJobMatchesParams{
		ScanEntries:  sweepScanEntries,
		GraceSeconds: int32(cfg.Grace / time.Second), //nolint:gosec // range checked above
		LeaseSeconds: DefaultConfig().LeaseSeconds,
	}
	deadline := now().Add(cfg.MaxDuration)
	for st.Deleted < int64(cfg.MaxRows) && now().Before(deadline) {
		arg.MaxRows = int32(min(sweepStatementRows, int64(cfg.MaxRows)-st.Deleted)) //nolint:gosec // at most sweepStatementRows
		res, err := store.SweepUnlistedJobMatches(ctx, arg)
		if err != nil {
			return st, err
		}
		st.Statements++
		st.Jobs += res.Jobs
		st.Deleted += res.Deleted
		st.Cursor = res.AfterID
		// A window with ripe entries whose cursor did not move hit the row cap: its postings
		// still have rows, and the next statement reads the same window again.
		capped := res.Ripe > 0 && !res.Advanced
		if !capped && res.Ripe < sweepScanEntries {
			st.CaughtUp = true
			return st, nil
		}
	}
	return st, nil
}
