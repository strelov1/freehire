package handler

import (
	"context"
	"errors"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/search/search"
	"golang.org/x/sync/singleflight"
)

const (
	firstPageFresh  = time.Minute
	firstPageMaxAge = 15 * time.Minute
	// Leave part of publicJobSearchTimeout for the visibility check and response.
	firstPageRefreshTimeout = 5 * time.Second
)

type firstSearchPage struct {
	visible func(context.Context, []int64) ([]int64, error)
	flight  singleflight.Group
	last    atomic.Pointer[firstPageSnapshot]
}

type firstPageSnapshot struct {
	result     search.SearchResult
	fetchedAt  time.Time
	refreshAt  time.Time
	generation string // SearchDB rollout generation that produced result
}

func firstPageQuery(vals url.Values, limit, offset int) bool {
	if limit != defaultLimit || offset != 0 {
		return false
	}
	for key := range vals {
		if key != "limit" && key != "offset" {
			return false
		}
	}
	return true
}

func (p *firstSearchPage) search(ctx context.Context, idx searcher, params search.SearchParams) (search.SearchResult, error) {
	// During a SearchDB rollout a snapshot of another generation may come from
	// another release, so it is not reused.
	generation, known := search.RolloutGeneration(ctx)
	fresh := func(s *firstPageSnapshot) bool {
		return s != nil && known && s.generation == generation && time.Now().Before(s.refreshAt)
	}
	snapshot := p.last.Load()
	if fresh(snapshot) {
		return p.visibleResults(ctx, snapshot.result)
	}
	flight := &p.flight
	if !known {
		// Nor is a load shared then: one begun before a job was hidden would
		// answer requests made after it.
		flight = new(singleflight.Group)
	}
	refresh := flight.DoChan(generation, func() (any, error) {
		current := p.last.Load()
		if fresh(current) {
			return current, nil
		}
		loadCtx, cancel := context.WithTimeout(context.Background(), firstPageRefreshTimeout)
		defer cancel()
		result, err := idx.Search(loadCtx, params)
		now := time.Now()
		switch {
		case err == nil:
			current = &firstPageSnapshot{result: result, fetchedAt: now, refreshAt: now.Add(firstPageFresh), generation: generation}
		case (errors.Is(err, search.ErrBusy) || errors.Is(err, context.DeadlineExceeded)) &&
			known && current != nil && current.generation == generation && now.Sub(current.fetchedAt) < firstPageMaxAge:
			current = &firstPageSnapshot{
				result: current.result, fetchedAt: current.fetchedAt, generation: generation,
				refreshAt: minTime(now.Add(search.BusyRetryAfter), current.fetchedAt.Add(firstPageMaxAge)),
			}
		default:
			return nil, err
		}
		p.last.Store(current)
		return current, nil
	})
	select {
	case <-ctx.Done():
		return search.SearchResult{}, ctx.Err()
	case loaded := <-refresh:
		if loaded.Err == nil {
			return p.visibleResults(ctx, loaded.Val.(*firstPageSnapshot).result)
		}
		return search.SearchResult{}, loaded.Err
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (p *firstSearchPage) visibleResults(ctx context.Context, res search.SearchResult) (search.SearchResult, error) {
	if len(res.Hits) == 0 {
		return res, nil
	}
	ids := make([]int64, 0, len(res.Hits))
	for _, hit := range res.Hits {
		ids = append(ids, hit.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, pendingRemovalsTimeout)
	defer cancel()
	visible, err := p.visible(ctx, ids)
	if err != nil {
		return search.SearchResult{}, err
	}
	eligible := make(map[int64]bool, len(visible))
	for _, id := range visible {
		eligible[id] = true
	}
	// Downstream code can reorder hits for ad placement. Never hand it the cached slice.
	kept := make([]search.JobDocument, 0, len(res.Hits))
	for _, hit := range res.Hits {
		if eligible[hit.ID] {
			kept = append(kept, hit)
		}
	}
	res.Total = max(res.Total-int64(len(res.Hits)-len(kept)), 0)
	res.Hits = kept
	return res, nil
}
