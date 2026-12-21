package notify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

// fakeSweepStore answers SweepUnlistedJobMatches from a script and records every call. A
// call past the script blocks until its context ends, like a delete waiting on a row lock.
type fakeSweepStore struct {
	results []db.SweepUnlistedJobMatchesRow
	errAt   int // 1-based call that fails; 0 never
	calls   []db.SweepUnlistedJobMatchesParams

	orphans      int64 // kept delivery times left to remove
	orphanLimits []int32
	orphanErr    error
	orphanBlocks bool // the cleanup waits until its context ends
	orphanCalls  int
	callsAtClean int // statements run before the cleanup
}

func (f *fakeSweepStore) DeleteOrphanSweptDeliveries(ctx context.Context, maxRows int32) (int64, error) {
	f.orphanCalls++
	f.orphanLimits = append(f.orphanLimits, maxRows)
	f.callsAtClean = len(f.calls)
	if f.orphanBlocks {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	n := min(f.orphans, int64(maxRows))
	f.orphans -= n
	return n, f.orphanErr
}

func (f *fakeSweepStore) SweepUnlistedJobMatches(ctx context.Context, arg db.SweepUnlistedJobMatchesParams) (db.SweepUnlistedJobMatchesRow, error) {
	f.calls = append(f.calls, arg)
	if len(f.calls) == f.errAt {
		return db.SweepUnlistedJobMatchesRow{}, errors.New("boom")
	}
	if len(f.calls) > len(f.results) {
		<-ctx.Done()
		return db.SweepUnlistedJobMatchesRow{}, ctx.Err()
	}
	return f.results[len(f.calls)-1], nil
}

func sweepConfig() SweepConfig {
	return SweepConfig{Grace: 7 * 24 * time.Hour, MaxRows: 200000, MaxDuration: time.Hour}
}

// The grace period and the claim's lease reach SQL in seconds, and each statement is bounded
// by the per-statement caps, not by the run's whole budget.
func TestSweepPassesItsBoundsToEachStatement(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{{Ripe: 10, AfterID: 42}}}
	if _, err := SweepUnlistedMatches(context.Background(), f, sweepConfig()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	want := db.SweepUnlistedJobMatchesParams{
		ScanEntries:  sweepScanEntries,
		GraceSeconds: 7 * 24 * 3600,
		LeaseSeconds: DefaultConfig().LeaseSeconds,
		MaxRows:      sweepStatementRows,
	}
	if len(f.calls) != 1 || f.calls[0] != want {
		t.Fatalf("calls = %+v, want one %+v", f.calls, want)
	}
}

// A full window keeps the run going; a short one that is finished means the sweep reached the
// grace boundary with nothing left behind it.
func TestSweepStopsOnceCaughtUp(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: sweepScanEntries, Jobs: 4, Deleted: 10, AfterID: 1000},
		{Ripe: 300, Jobs: 1, Deleted: 5, AfterID: 1300},
	}}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	want := SweepStats{Statements: 2, Jobs: 5, Deleted: 15, CaughtUp: true, Cursor: 1300}
	if st != want {
		t.Errorf("stats = %+v, want %+v", st, want)
	}
}

// Nothing past the grace period: one statement, caught up, the cursor where it was.
func TestSweepWithNothingRipeIsCaughtUp(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{{AfterID: 77}}}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.Statements != 1 || !st.CaughtUp || st.Cursor != 77 {
		t.Errorf("stats = %+v, want one statement, caught up at 77", st)
	}
}

// A statement whose batch was full left the cursor in place, even on a short window: the run
// reads the same window again instead of reporting itself caught up.
func TestSweepRereadsAWindowWhoseBatchWasFull(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: 200, Jobs: 3, Deleted: sweepStatementRows, FullBatch: true, AfterID: 500},
		{Ripe: 200, Jobs: 3, Deleted: 12, AfterID: 700},
	}}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.Statements != 2 || !st.CaughtUp || st.Deleted != sweepStatementRows+12 || st.Cursor != 700 {
		t.Errorf("stats = %+v, want two statements, caught up at 700", st)
	}
}

// A row still leased to a send holds the cursor; the run stops rather than reading the same
// window until the lease ends, and does not report itself caught up. Held wins over a full
// batch, so a window full of leased rows cannot spin either.
func TestSweepStopsAtAHeldRow(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: sweepScanEntries, Jobs: 2, Deleted: 4, FullBatch: true, Held: true, AfterID: 500},
		{Ripe: sweepScanEntries, AfterID: 9999},
	}}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	want := SweepStats{Statements: 1, Jobs: 2, Deleted: 4, Held: true, Cursor: 500}
	if st != want {
		t.Errorf("stats = %+v, want %+v", st, want)
	}
}

// The run's row budget shrinks the last statement's cap and then ends the run, not caught up.
func TestSweepStopsAtItsRowBudget(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: sweepScanEntries, Deleted: sweepStatementRows, FullBatch: true, AfterID: 1},
		{Ripe: sweepScanEntries, Deleted: 1000, FullBatch: true, AfterID: 1},
	}}
	cfg := sweepConfig()
	cfg.MaxRows = sweepStatementRows + 1000
	st, err := SweepUnlistedMatches(context.Background(), f, cfg)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(f.calls) != 2 || f.calls[1].MaxRows != 1000 {
		t.Fatalf("calls = %+v, want a second statement capped at 1000", f.calls)
	}
	if st.CaughtUp || st.Deleted != int64(cfg.MaxRows) {
		t.Errorf("stats = %+v, want the budget spent and not caught up", st)
	}
}

// The run's deadline covers the statement in flight too: one still running then, such as a
// delete waiting on a row lock, is cancelled, and the run ends without an error with what the
// earlier statements committed.
func TestSweepCancelsAStatementBlockedPastTheDeadline(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{{Ripe: sweepScanEntries, Deleted: 7, AfterID: 9}}}
	cfg := sweepConfig()
	cfg.MaxDuration = 200 * time.Millisecond
	st, err := SweepUnlistedMatches(context.Background(), f, cfg)
	if err != nil {
		t.Fatalf("sweep: %v, want a bounded stop", err)
	}
	if len(f.calls) != 2 || st.Statements != 1 || st.Deleted != 7 || st.Cursor != 9 || st.CaughtUp {
		t.Errorf("calls=%d stats=%+v, want the first statement's progress and the second cut", len(f.calls), st)
	}

	// The cleanup that opens the run is under the same deadline.
	blocked := &fakeSweepStore{orphanBlocks: true}
	if st, err := SweepUnlistedMatches(context.Background(), blocked, cfg); err != nil || len(blocked.calls) != 0 {
		t.Errorf("blocked cleanup: err=%v statements=%d stats=%+v, want a bounded stop before any statement",
			err, len(blocked.calls), st)
	}
}

// A run cancelled from outside (SIGTERM) is an error, not a bounded stop.
func TestSweepReportsACancelledRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeSweepStore{}
	if _, err := SweepUnlistedMatches(ctx, f, sweepConfig()); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

// A run first removes, once, the delivery times kept for subscriptions deleted since; a
// failure there ends the run before any statement.
func TestSweepRemovesOrphanedDeliveryTimesFirst(t *testing.T) {
	f := &fakeSweepStore{orphans: 3, results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: sweepScanEntries, AfterID: 1000},
		{Ripe: 10, AfterID: 1010},
	}}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if f.orphanCalls != 1 || f.callsAtClean != 0 || st.Orphans != 3 || st.Statements != 2 {
		t.Errorf("cleanups=%d (after %d statements) stats=%+v, want one cleanup first and its count",
			f.orphanCalls, f.callsAtClean, st)
	}

	broken := &fakeSweepStore{orphanErr: errors.New("boom")}
	if _, err := SweepUnlistedMatches(context.Background(), broken, sweepConfig()); err == nil || len(broken.calls) != 0 {
		t.Errorf("err=%v statements=%d, want the cleanup's error and no statement", err, len(broken.calls))
	}
}

// The orphan cleanup spends the run's row budget: orphans and swept rows together never pass
// MaxRows, and orphans that use it all leave the sweep without a statement.
func TestSweepCountsOrphansAgainstTheRowCap(t *testing.T) {
	cfg := sweepConfig()
	cfg.MaxRows = 1
	f := &fakeSweepStore{orphans: 2, results: []db.SweepUnlistedJobMatchesRow{{Ripe: sweepScanEntries, Deleted: 1, FullBatch: true, AfterID: 1}}}
	st, err := SweepUnlistedMatches(context.Background(), f, cfg)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.Orphans != 1 || st.Deleted != 0 || len(f.calls) != 0 || len(f.orphanLimits) != 1 || f.orphanLimits[0] != 1 {
		t.Errorf("stats=%+v limits=%v statements=%d, want one orphan removed, no sweep", st, f.orphanLimits, len(f.calls))
	}

	cfg.MaxRows = sweepStatementRows + 10
	f = &fakeSweepStore{orphans: sweepStatementRows + 4, results: []db.SweepUnlistedJobMatchesRow{{Ripe: 1, Deleted: 6, AfterID: 1}}}
	st, err = SweepUnlistedMatches(context.Background(), f, cfg)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.Orphans != sweepStatementRows+4 || len(f.calls) != 1 || f.calls[0].MaxRows != 6 {
		t.Errorf("stats=%+v limits=%v calls=%+v, want the sweep to get the 6 rows left", st, f.orphanLimits, f.calls)
	}
	if got := st.Orphans + st.Deleted; got > int64(cfg.MaxRows) {
		t.Errorf("total deleted %d exceeds MaxRows %d", got, cfg.MaxRows)
	}
}

// A failed statement ends the run with its error and what the earlier ones did.
func TestSweepReturnsTheErrorWithItsProgress(t *testing.T) {
	f := &fakeSweepStore{
		results: []db.SweepUnlistedJobMatchesRow{{Ripe: sweepScanEntries, Deleted: 7, AfterID: 9}},
		errAt:   2,
	}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig())
	if err == nil {
		t.Fatal("sweep: want the statement's error")
	}
	if st.Statements != 1 || st.Deleted != 7 || st.Cursor != 9 {
		t.Errorf("stats = %+v, want the first statement's progress", st)
	}
}

// A grace shorter than notify's freshness window and a day (it could delete a match notify
// may still deliver, or one a late send is about to stamp), one too large for SQL, or no row
// budget is refused before any statement runs.
func TestSweepRefusesABadConfig(t *testing.T) {
	for name, cfg := range map[string]SweepConfig{
		"zero grace":        {Grace: 0, MaxRows: 10, MaxDuration: time.Minute},
		"freshness only":    {Grace: DefaultConfig().FreshnessWindow, MaxRows: 10, MaxDuration: time.Minute},
		"under the margin":  {Grace: DefaultConfig().FreshnessWindow + sweepGraceMargin - time.Second, MaxRows: 10, MaxDuration: time.Minute},
		"huge grace":        {Grace: 100 * 365 * 24 * time.Hour, MaxRows: 10, MaxDuration: time.Minute},
		"no max rows":       {Grace: 7 * 24 * time.Hour, MaxRows: 0, MaxDuration: time.Minute},
		"negative max rows": {Grace: 7 * 24 * time.Hour, MaxRows: -1, MaxDuration: time.Minute},
	} {
		f := &fakeSweepStore{}
		if _, err := SweepUnlistedMatches(context.Background(), f, cfg); err == nil {
			t.Errorf("%s: want an error", name)
		}
		if len(f.calls) != 0 {
			t.Errorf("%s: ran %d statements", name, len(f.calls))
		}
	}
}
