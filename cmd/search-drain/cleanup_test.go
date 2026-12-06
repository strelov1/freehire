package main

import (
	"context"
	"errors"
	"testing"
)

type fakeReaper struct {
	batches []int64
	err     error
	calls   int
}

func (f *fakeReaper) DeleteIneligibleSearchOutbox(_ context.Context, maxRows int32) (int64, error) {
	if maxRows != cleanupBatch {
		panic("unexpected bound")
	}
	f.calls++
	if f.calls > len(f.batches) {
		return 0, f.err
	}
	return f.batches[f.calls-1], nil
}

func TestCleanupReapsUntilABatchComesBackShort(t *testing.T) {
	f := &fakeReaper{batches: []int64{cleanupBatch, cleanupBatch, 7}}
	if code := cleanup(context.Background(), f); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if f.calls != 3 {
		t.Fatalf("calls = %d, want 3", f.calls)
	}
}

func TestCleanupReportsADatabaseError(t *testing.T) {
	f := &fakeReaper{batches: []int64{cleanupBatch}, err: errors.New("down")}
	if code := cleanup(context.Background(), f); code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
}
