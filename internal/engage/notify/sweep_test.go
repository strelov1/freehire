package notify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

// fakeSweepStore answers SweepUnlistedJobMatches from a script and records every call.
type fakeSweepStore struct {
	results []db.SweepUnlistedJobMatchesRow
	errAt   int // 1-based call that fails; 0 never
	calls   []db.SweepUnlistedJobMatchesParams
}

func (f *fakeSweepStore) SweepUnlistedJobMatches(_ context.Context, arg db.SweepUnlistedJobMatchesParams) (db.SweepUnlistedJobMatchesRow, error) {
	f.calls = append(f.calls, arg)
	if len(f.calls) == f.errAt {
		return db.SweepUnlistedJobMatchesRow{}, errors.New("boom")
	}
	if len(f.calls) > len(f.results) {
		return db.SweepUnlistedJobMatchesRow{}, nil
	}
	return f.results[len(f.calls)-1], nil
}

func sweepConfig() SweepConfig {
	return SweepConfig{Grace: 7 * 24 * time.Hour, MaxRows: 200000, MaxDuration: time.Hour}
}

func fixedNow() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC) }

// The grace period and the claim's lease reach SQL in seconds, and each statement is bounded
// by the per-statement caps, not by the run's whole budget.
func TestSweepPassesItsBoundsToEachStatement(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{{Ripe: 10, Advanced: true, AfterID: 42}}}
	if _, err := SweepUnlistedMatches(context.Background(), f, sweepConfig(), fixedNow); err != nil {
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

// A full window keeps the run going; a short one whose cursor moved means the sweep reached
// the grace boundary with nothing left behind it.
func TestSweepStopsOnceCaughtUp(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: sweepScanEntries, Jobs: 4, Deleted: 10, Advanced: true, AfterID: 1000},
		{Ripe: 300, Jobs: 1, Deleted: 5, Advanced: true, AfterID: 1300},
	}}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig(), fixedNow)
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
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig(), fixedNow)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.Statements != 1 || !st.CaughtUp || st.Cursor != 77 {
		t.Errorf("stats = %+v, want one statement, caught up at 77", st)
	}
}

// A statement that hit its row cap left the cursor in place, even on a short window: the run
// reads the same window again instead of reporting itself caught up.
func TestSweepRereadsAWindowThatHitTheRowCap(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: 200, Jobs: 3, Deleted: sweepStatementRows, Advanced: false, AfterID: 500},
		{Ripe: 200, Jobs: 3, Deleted: 12, Advanced: true, AfterID: 700},
	}}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig(), fixedNow)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.Statements != 2 || !st.CaughtUp || st.Deleted != sweepStatementRows+12 || st.Cursor != 700 {
		t.Errorf("stats = %+v, want two statements, caught up at 700", st)
	}
}

// The run's row budget shrinks the last statement's cap and then ends the run, not caught up.
func TestSweepStopsAtItsRowBudget(t *testing.T) {
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{
		{Ripe: sweepScanEntries, Deleted: sweepStatementRows, AfterID: 1},
		{Ripe: sweepScanEntries, Deleted: 1000, AfterID: 1},
	}}
	cfg := sweepConfig()
	cfg.MaxRows = sweepStatementRows + 1000
	st, err := SweepUnlistedMatches(context.Background(), f, cfg, fixedNow)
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

// Past its duration the run starts no further statement, even with work left.
func TestSweepStopsAtItsDeadline(t *testing.T) {
	full := db.SweepUnlistedJobMatchesRow{Ripe: sweepScanEntries, Advanced: true}
	f := &fakeSweepStore{results: []db.SweepUnlistedJobMatchesRow{full, full, full, full}}
	clock := fixedNow()
	now := func() time.Time {
		at := clock
		clock = clock.Add(time.Minute)
		return at
	}
	cfg := sweepConfig()
	cfg.MaxDuration = 150 * time.Second
	st, err := SweepUnlistedMatches(context.Background(), f, cfg, now)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	// The deadline is read once at the start (t0); statements start at t0+1m and t0+2m.
	if st.Statements != 2 || st.CaughtUp {
		t.Errorf("stats = %+v, want two statements and not caught up", st)
	}
}

// A failed statement ends the run with its error and what the earlier ones did.
func TestSweepReturnsTheErrorWithItsProgress(t *testing.T) {
	f := &fakeSweepStore{
		results: []db.SweepUnlistedJobMatchesRow{{Ripe: sweepScanEntries, Deleted: 7, Advanced: true, AfterID: 9}},
		errAt:   2,
	}
	st, err := SweepUnlistedMatches(context.Background(), f, sweepConfig(), fixedNow)
	if err == nil {
		t.Fatal("sweep: want the statement's error")
	}
	if st.Statements != 1 || st.Deleted != 7 || st.Cursor != 9 {
		t.Errorf("stats = %+v, want the first statement's progress", st)
	}
}

// A grace under a second or no row budget is refused before any statement runs.
func TestSweepRefusesABadConfig(t *testing.T) {
	for name, cfg := range map[string]SweepConfig{
		"zero grace":   {Grace: 0, MaxRows: 10, MaxDuration: time.Minute},
		"no max rows":  {Grace: time.Hour, MaxRows: 0, MaxDuration: time.Minute},
		"huge grace":   {Grace: 100 * 365 * 24 * time.Hour, MaxRows: 10, MaxDuration: time.Minute},
		"neg max rows": {Grace: time.Hour, MaxRows: -1, MaxDuration: time.Minute},
	} {
		f := &fakeSweepStore{}
		if _, err := SweepUnlistedMatches(context.Background(), f, cfg, fixedNow); err == nil {
			t.Errorf("%s: want an error", name)
		}
		if len(f.calls) != 0 {
			t.Errorf("%s: ran %d statements", name, len(f.calls))
		}
	}
}
