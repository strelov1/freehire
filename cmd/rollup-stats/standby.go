package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/worker"
)

type snapshotPool interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

// readStandbySnapshot opens a read-only transaction on every attempt because a
// recovery conflict aborts the current transaction. SET LOCAL confines the
// statement timeout to the measurement, even when the connection is reused.
func readStandbySnapshot(ctx context.Context, pool snapshotPool, name string, isolation pgx.TxIsoLevel, timeout string, measure func(pgx.Tx) error) error {
	opts := pgx.TxOptions{IsoLevel: isolation, AccessMode: pgx.ReadOnly}
	_, err := worker.RetryStandbyConflict(ctx, name, func() (struct{}, error) {
		return struct{}{}, pgx.BeginTxFunc(ctx, pool, opts, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '"+timeout+"'"); err != nil {
				return fmt.Errorf("set statement_timeout: %w", err)
			}
			return measure(tx)
		})
	})
	return err
}
