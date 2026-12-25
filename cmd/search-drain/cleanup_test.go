package main

import (
	"context"
	"errors"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
)

// fakeSweeper answers one step per call; a step past the reaped list finds nothing left.
type fakeSweeper struct {
	ceiling int64
	reaped  []int64
	err     error
	after   []int64
}

func (f *fakeSweeper) SearchOutboxMaxID(context.Context) (int64, error) { return f.ceiling, nil }

func (f *fakeSweeper) ReapIneligibleSearchOutboxAfter(_ context.Context, arg db.ReapIneligibleSearchOutboxAfterParams) (db.ReapIneligibleSearchOutboxAfterRow, error) {
	if arg.Ceiling != f.ceiling || arg.MaxRows != cleanupBatch {
		panic("unexpected bounds")
	}
	step := len(f.after)
	f.after = append(f.after, arg.AfterID)
	if step == len(f.reaped) {
		return db.ReapIneligibleSearchOutboxAfterRow{}, f.err
	}
	return db.ReapIneligibleSearchOutboxAfterRow{LastID: arg.AfterID + cleanupBatch, Reaped: f.reaped[step]}, nil
}

func TestCleanupWalksTheQueueByCursorUntilNothingIsLeft(t *testing.T) {
	f := &fakeSweeper{ceiling: 3 * cleanupBatch, reaped: []int64{5, 0, 7}}
	if code := cleanup(context.Background(), f); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	want := []int64{0, cleanupBatch, 2 * cleanupBatch, 3 * cleanupBatch}
	if len(f.after) != len(want) {
		t.Fatalf("cursors = %v, want %v", f.after, want)
	}
	for i := range want {
		if f.after[i] != want[i] {
			t.Fatalf("cursors = %v, want %v", f.after, want)
		}
	}
}

func TestCleanupReportsADatabaseError(t *testing.T) {
	f := &fakeSweeper{ceiling: cleanupBatch, reaped: []int64{1}, err: errors.New("down")}
	if code := cleanup(context.Background(), f); code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
}
