package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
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

func (f *flakyCounter) ListSourceStats(context.Context) ([]db.ListSourceStatsRow, error) {
	return nil, nil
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

type snapshotPoolFunc func(context.Context, pgx.TxOptions) (pgx.Tx, error)

func (f snapshotPoolFunc) BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
	return f(ctx, opts)
}

type snapshotTx struct {
	pgx.Tx
	statement  string
	committed  bool
	rolledBack bool
}

func (tx *snapshotTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	tx.statement = sql
	return pgconn.CommandTag{}, nil
}

func (tx *snapshotTx) Commit(context.Context) error {
	tx.committed = true
	return nil
}

func (tx *snapshotTx) Rollback(context.Context) error {
	if tx.committed || tx.rolledBack {
		return pgx.ErrTxClosed
	}
	tx.rolledBack = true
	return nil
}

func TestReadStandbySnapshotRetriesInANewTransaction(t *testing.T) {
	t.Cleanup(worker.SetStandbyConflictPause(0))
	first, second := &snapshotTx{}, &snapshotTx{}
	var begins, measurements int
	pool := snapshotPoolFunc(func(_ context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
		if opts.AccessMode != pgx.ReadOnly || opts.IsoLevel != pgx.RepeatableRead {
			t.Fatalf("unexpected transaction options: %+v", opts)
		}
		begins++
		switch begins {
		case 1:
			return first, nil
		case 2:
			if !first.rolledBack || first.committed {
				t.Fatal("the conflicting transaction must be rolled back before the retry")
			}
			return second, nil
		default:
			t.Fatalf("unexpected transaction %d", begins)
			return nil, nil
		}
	})
	err := readStandbySnapshot(context.Background(), pool, "coverage", pgx.RepeatableRead, "10min", func(tx pgx.Tx) error {
		measurements++
		if got := tx.(*snapshotTx).statement; got != "SET LOCAL statement_timeout = '10min'" {
			t.Fatalf("timeout not set before measurement: %q", got)
		}
		if tx == first {
			return recoveryConflict
		}
		return nil
	})
	if err != nil || begins != 2 || measurements != 2 || !second.committed {
		t.Errorf("err = %v, transactions = %d, measurements = %d, retry committed = %t", err, begins, measurements, second.committed)
	}
}
