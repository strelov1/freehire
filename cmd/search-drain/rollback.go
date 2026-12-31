package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// FREEHIRE_SEARCHDB_ROLLBACK=1 on the single SearchDB drain keeps the existing
// Meili jobs index ready for rollback. Set MEILI_ROLLBACK_URL and MEILI_ROLLBACK_KEY.
// Set FACETD_ROLLBACK_URL only while rollback readers also need legacy facets.
// Start from matching indexes. This covers outbox changes only, not rebuilds.
type rollbackWrites struct {
	client *search.Client
	facets *facetdMirror
	failed bool // Drain submits and settles waves on one goroutine.
}

func drainClients(ctx context.Context, primaryURL, primaryKey string) (*search.Client, *rollbackWrites, error) {
	w, err := search.NewJobWriters(ctx, primaryURL, primaryKey)
	if err != nil {
		return nil, nil, err
	}
	if w.Rollback == nil {
		return w.Primary, nil, nil
	}
	r := &rollbackWrites{client: w.Rollback}
	if w.Facets != nil {
		r.facets = &facetdMirror{client: w.Facets, timeout: defaultFacetdTimeout}
	}
	return w.Primary, r, nil
}

// The classic retry pass owns facetd_outbox. Refuse a pilot with any
// outstanding IDs, including leased and dead-lettered entries. Pilot retries
// always re-read current rows through the two original drain queues.
func (r *rollbackWrites) checkFacetQueue(ctx context.Context, store facetdRetryStore) error {
	if r == nil || r.facets == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	pending, dead, err := store.Stats(ctx)
	if err != nil {
		return errors.New("cannot check rollback facetd_outbox")
	}
	if pending != 0 || dead != 0 {
		return fmt.Errorf("rollback requires an empty facetd_outbox (pending=%d dead=%d)", pending, dead)
	}
	return nil
}

// Submit in the drain's original order to both engines. Both receipts
// precede acknowledgement. Neither SDK errors nor task bodies are safe
// to log here. A failed pilot wave keeps its lease and attempt budget.
func (r *rollbackWrites) submit(primary *search.Client, facetd *facetdMirror, w search.FacetdWrite,
	send func(*search.Client) (searchdrain.Wait, error)) (searchdrain.Wait, error) {
	live, err := send(primary)
	if r == nil {
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			if err := live(ctx); err != nil {
				return err
			}
			facetd.Apply(ctx, w)
			return nil
		}, nil
	}
	backup, backupErr := send(r.client)
	if err != nil || backupErr != nil {
		r.failed = true
	}
	return func(ctx context.Context) error {
		liveOK := err == nil && live(ctx) == nil
		backupOK := backupErr == nil && backup(ctx) == nil
		if !liveOK || !backupOK {
			r.failed = true
			return fmt.Errorf("%w: jobs confirmation failed (SearchDB confirmed=%t, Meili confirmed=%t)", searchdrain.ErrSkipWave, liveOK, backupOK)
		}
		// The classic mirror may enqueue and continue. The pilot requires
		// a positive receipt before ack and never enqueues a second retry.
		if m := r.facets; m != nil && !w.Empty() {
			wctx, cancel := context.WithTimeout(ctx, m.timeout)
			defer cancel()
			if m.down.Load() || m.client.Write(wctx, w) != nil {
				m.down.Store(true)
				r.failed = true
				return fmt.Errorf("%w: rollback facetd write unconfirmed", searchdrain.ErrSkipWave)
			}
		}
		return nil
	}, nil
}
