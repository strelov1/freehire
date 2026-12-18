package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/strelov1/freehire/internal/ingest/catalogstats"
	"github.com/strelov1/freehire/internal/platform/cache"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// recoveryConflict is what the standby answers when replay cancels a running statement,
// as it did to the source and embedding-coverage scans on 2026-12-16.
var recoveryConflict = &pgconn.PgError{Code: "40001", Message: "canceling statement due to conflict with recovery"}

type flakySourceAggregator struct {
	errs  []error
	rows  []db.AggregateOpenJobsBySourceRow
	calls int
}

func (f *flakySourceAggregator) AggregateOpenJobsBySource(context.Context) ([]db.AggregateOpenJobsBySourceRow, error) {
	err := f.errs[f.calls]
	f.calls++
	if err != nil {
		return nil, err
	}
	return f.rows, nil
}

func TestOpenJobsBySourceRerunsAScanTheStandbyCancelled(t *testing.T) {
	t.Cleanup(worker.SetStandbyConflictPause(0))
	reader := &flakySourceAggregator{
		errs: []error{recoveryConflict, nil},
		rows: []db.AggregateOpenJobsBySourceRow{{Source: "workday", OpenJobs: 1_274_281}},
	}

	got, err := openJobsBySource(context.Background(), reader)
	if err != nil {
		t.Fatalf("openJobsBySource after one recovery conflict: %v", err)
	}
	if reader.calls != 2 || len(got) != 1 || got[0].Source != "workday" {
		t.Errorf("calls = %d, rows = %+v; want the rerun's one workday row", reader.calls, got)
	}
}

type flakyCounter struct {
	errs  []error
	row   db.CountCatalogueScaleRow
	calls int
}

func (f *flakyCounter) CountCatalogueScale(context.Context) (db.CountCatalogueScaleRow, error) {
	err := f.errs[f.calls]
	f.calls++
	return f.row, err
}

func TestPublishSnapshotRerunsACountTheStandbyCancelled(t *testing.T) {
	t.Cleanup(worker.SetStandbyConflictPause(0))
	ctx := context.Background()
	c := cache.NewMemory()
	counts := &flakyCounter{errs: []error{recoveryConflict, nil}, row: db.CountCatalogueScaleRow{OpenJobs: 3_300_658, Companies: 294_282}}

	if err := publishSnapshot(ctx, counts, c, &stubRecorder{}, 95, 2_075_865); err != nil {
		t.Fatalf("publishSnapshot after one recovery conflict: %v", err)
	}
	if got := catalogstats.Load(ctx, c, failingEstimator{}); !got.Exact || got.OpenJobs != 3_300_658 {
		t.Errorf("published = %+v, want the rerun's exact 3300658", got)
	}
}

func TestRerunOnStandbyConflictStartsAFreshAttempt(t *testing.T) {
	t.Cleanup(worker.SetStandbyConflictPause(0))
	attempts := 0
	err := rerunOnStandbyConflict(context.Background(), "coverage", func() error {
		attempts++
		if attempts == 1 {
			return recoveryConflict
		}
		return nil
	})
	if err != nil || attempts != 2 {
		t.Errorf("err = %v after %d attempts, want success on the second", err, attempts)
	}
}
