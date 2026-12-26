//go:build integration

package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// A wave shorter than asked for ends a drain run, so a full queue must fill it. Writers re-stamp a
// queued job with a new id all the time, and one that did so between the claim's snapshot and its
// row lock used to drop out of the wave.
func TestClaimSearchOutboxBatchIsFullWhileEntriesAreRestamped(t *testing.T) {
	const queued, batch = 6000, 4000
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	if _, err := pool.Exec(ctx, `
		WITH j AS (
			INSERT INTO jobs (source, external_id, url, title, company, company_slug, description, public_slug)
			SELECT 'test', 'e-' || n, 'https://example.test/' || n, 'Engineer', 'Acme', 'acme', 'Text.', 'job-' || n
			FROM generate_series(1, $1::int) n
			RETURNING id
		)
		INSERT INTO search_outbox (job_id, job_posted_at) SELECT id, now() FROM j`, queued); err != nil {
		t.Fatal(err)
	}

	stop, stopped := make(chan struct{}), make(chan error, 1)
	go func() {
		// Sixty jobs at a time, over and over.
		for part := 0; ; part = (part + 1) % 100 {
			select {
			case <-stop:
				stopped <- nil
				return
			default:
			}
			if _, err := pool.Exec(ctx, `UPDATE search_outbox SET id = DEFAULT WHERE job_id % 100 = $1`, part); err != nil {
				stopped <- err
				return
			}
		}
	}()

	// The table lock lets the release in between two re-stamps. Both lock many rows in no fixed
	// order, so side by side they could wait for each other.
	release := func() error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `LOCK TABLE search_outbox IN SHARE ROW EXCLUSIVE MODE`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE search_outbox SET claimed_at = NULL`)
			return err
		})
	}
	for range 20 {
		claimed, err := q.ClaimSearchOutboxBatch(ctx, ClaimSearchOutboxBatchParams{LeaseSeconds: 600, BatchSize: batch})
		if err != nil {
			t.Error(err)
			break
		}
		if len(claimed) != batch {
			t.Errorf("claimed %d of %d queued entries, want %d", len(claimed), queued, batch)
			break
		}
		if err := release(); err != nil {
			t.Error(err)
			break
		}
	}
	close(stop)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
}
