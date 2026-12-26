package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/strelov1/freehire/internal/search/search"
)

// facetdRebuild is the rebuilder over facetd's /rebuild/* endpoints. It sends the same
// search.JobDocument values the Meilisearch rebuild gets.
type facetdRebuild struct{ c *search.FacetdClient }

func newFacetdRebuild(baseURL string) *facetdRebuild {
	// commit builds and snapshots a catalogue-sized index in one request
	return &facetdRebuild{search.NewFacetdClient(baseURL, &http.Client{Timeout: 20 * time.Minute})}
}

func (f *facetdRebuild) Prepare(ctx context.Context) error { return f.c.RebuildStep(ctx, "begin") }
func (f *facetdRebuild) Promote(ctx context.Context) error { return f.c.RebuildStep(ctx, "commit") }
func (f *facetdRebuild) Cleanup(ctx context.Context) error { return f.c.RebuildStep(ctx, "abort") }

func (f *facetdRebuild) Push(ctx context.Context, docs []search.JobDocument) error {
	return f.c.RebuildPush(ctx, docs)
}

// teeRebuild runs a rebuild on the primary (Meilisearch) and mirrors it to the secondary
// (facetd). The secondary can never fail the primary: its first error is logged, it is
// aborted, and from then on it is skipped for the rest of the run.
type teeRebuild struct {
	primary, secondary rebuilder
	secondaryDown      bool
}

func (t *teeRebuild) secondaryFailed(ctx context.Context, step string, err error) {
	log.Printf("reindex: facetd %s failed, its rebuild is aborted and the Meilisearch reindex continues: %v", step, err)
	t.secondaryDown = true
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_ = t.secondary.Cleanup(cctx)
}

func (t *teeRebuild) Prepare(ctx context.Context) error {
	if err := t.primary.Prepare(ctx); err != nil {
		return err
	}
	if err := t.secondary.Prepare(ctx); err != nil {
		t.secondaryFailed(ctx, "prepare", err)
	}
	return nil
}

func (t *teeRebuild) Push(ctx context.Context, docs []search.JobDocument) error {
	if err := t.primary.Push(ctx, docs); err != nil {
		return err
	}
	if !t.secondaryDown {
		if err := t.secondary.Push(ctx, docs); err != nil {
			t.secondaryFailed(ctx, "push", err)
		}
	}
	return nil
}

func (t *teeRebuild) Promote(ctx context.Context) error {
	if err := t.primary.Promote(ctx); err != nil {
		return err
	}
	if !t.secondaryDown {
		if err := t.secondary.Promote(ctx); err != nil {
			t.secondaryFailed(ctx, "promote", err)
		}
	}
	return nil
}

func (t *teeRebuild) Cleanup(ctx context.Context) error {
	err := t.primary.Cleanup(ctx)
	if !t.secondaryDown {
		if serr := t.secondary.Cleanup(ctx); serr != nil {
			log.Printf("reindex: facetd cleanup (best-effort): %v", serr)
		}
	}
	return err
}

// retryFacetd rebuilds facetd alone once after it fell out of the tee, and reports whether
// it now holds this run's catalogue. Without it facetd keeps its old generation: the drain
// replays only search_outbox rows, never the derived fields a full rebuild recomputes
// (reality.class, closure geography), so facetd's answers stay stale until the next rebuild.
func retryFacetd(ctx context.Context, t *teeRebuild, retry func(context.Context, rebuilder) error) bool {
	log.Printf("reindex: facetd fell out of the rebuild, rebuilding it alone")
	if err := retry(ctx, t.secondary); err != nil {
		// facetd kept its old generation and never saw these rows' changes; the drain still owes them to it
		log.Printf("reindex: facetd retry failed, search_outbox entries kept for the drain: %v", err)
		return false
	}
	return true
}
