package worker

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
)

// WithLocal runs read in a transaction under one SET LOCAL setting, such as "work_mem = '1GB'".
func WithLocal[T any](ctx context.Context, pool *pgxpool.Pool, setting string, read func(context.Context, *db.Queries) (T, error)) (T, error) {
	var result T
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL "+setting); err != nil {
			return err
		}
		var err error
		result, err = read(ctx, db.New(tx))
		return err
	})
	return result, err
}
