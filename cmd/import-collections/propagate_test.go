package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// fakeCopier updates every posting it is given but one per batch, fails the calls errs scripts
// and records the first id of each batch.
type fakeCopier struct {
	errs   []error
	starts []int64
	sizes  []int
}

func (f *fakeCopier) CopyCompanyCollectionsToJobs(_ context.Context, ids []int64) (int64, error) {
	i := len(f.starts)
	f.starts, f.sizes = append(f.starts, ids[0]), append(f.sizes, len(ids))
	if i < len(f.errs) && f.errs[i] != nil {
		return 0, f.errs[i]
	}
	return int64(len(ids)) - 1, nil
}

var deadlock = &pgconn.PgError{Code: "40P01"}

func init() { deadlockBackoff = 0 }

// jobIDs is 1..n.
func jobIDs(n int) []int64 {
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i) + 1
	}
	return ids
}

func TestCopyToJobs_SplitsTheListAndSumsWhatChanged(t *testing.T) {
	f := &fakeCopier{}
	total, err := copyToJobs(context.Background(), f, jobIDs(2*propagateBatchSize+7))
	if err != nil {
		t.Fatalf("copyToJobs: %v", err)
	}
	if want := []int{propagateBatchSize, propagateBatchSize, 7}; !slices.Equal(f.sizes, want) {
		t.Errorf("batch sizes = %v, want %v", f.sizes, want)
	}
	if want := int64(2*propagateBatchSize + 7 - 3); total != want {
		t.Errorf("total = %d, want %d: the count is what the statement changed, not what it was given", total, want)
	}
}

func TestCopyToJobs_RetriesADeadlockedBatch(t *testing.T) {
	f := &fakeCopier{errs: []error{nil, deadlock, deadlock}}
	if _, err := copyToJobs(context.Background(), f, jobIDs(3*propagateBatchSize)); err != nil {
		t.Fatalf("copyToJobs: %v", err)
	}
	const second, third = propagateBatchSize + 1, 2*propagateBatchSize + 1
	if want := []int64{1, second, second, second, third}; !slices.Equal(f.starts, want) {
		t.Errorf("batches started at %v, want %v (the deadlocked batch must be re-run, not skipped)", f.starts, want)
	}
}

func TestCopyToJobs_GivesUpOnAPersistentDeadlock(t *testing.T) {
	f := &fakeCopier{errs: slices.Repeat([]error{deadlock}, maxDeadlockRetries+1)}
	if _, err := copyToJobs(context.Background(), f, jobIDs(1)); !errors.Is(err, deadlock) {
		t.Fatalf("copyToJobs err = %v, want the deadlock after %d retries", err, maxDeadlockRetries)
	}
	if len(f.starts) != maxDeadlockRetries+1 {
		t.Errorf("attempts = %d, want %d", len(f.starts), maxDeadlockRetries+1)
	}
}

func TestCopyToJobs_StopsAtAnotherError(t *testing.T) {
	f := &fakeCopier{errs: []error{nil, errors.New("connection refused")}}
	total, err := copyToJobs(context.Background(), f, jobIDs(3*propagateBatchSize))
	if err == nil {
		t.Fatal("copyToJobs swallowed a non-deadlock error")
	}
	if len(f.starts) != 2 || total != propagateBatchSize-1 {
		t.Errorf("calls = %d, total = %d, want 2 calls and the first batch counted", len(f.starts), total)
	}
}
