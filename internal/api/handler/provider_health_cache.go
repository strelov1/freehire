package handler

import (
	"context"
	"sync"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"golang.org/x/sync/singleflight"
)

// providerHealthCacheTTL is how long one provider health rollup is served. The rollup joins every
// board_health row against the whole boards catalogue (hundreds of thousands of rows, ~1-2 s of
// database CPU per call), and every job card's source badge reads /sources on page load, so uncached
// it ran on every visit and became the largest CPU consumer of the database. Board health moves once
// per crawl run, so a minute-old rollup is as true as a live one.
const providerHealthCacheTTL = time.Minute

const providerHealthLoadTimeout = 10 * time.Second

// providerHealthCache keeps the provider health rollup in process for providerHealthCacheTTL, shared
// by /sources and /status. Concurrent misses share one query through flight. A failed query is not
// stored.
type providerHealthCache struct {
	load func(context.Context) ([]db.ProviderHealthRollupRow, error)
	// now is injectable so expiry is testable without sleeping.
	now func() time.Time

	flight  singleflight.Group
	mu      sync.Mutex
	rows    []db.ProviderHealthRollupRow
	expires time.Time
}

func newProviderHealthCache(queries *db.Queries) *providerHealthCache {
	return &providerHealthCache{load: queries.ProviderHealthRollup, now: time.Now}
}

// get returns the cached rollup, loading it when absent or expired. The slice is shared and must not
// be modified; callers that fold or rewrite rows copy first (foldHealthFamilies builds a new slice).
func (s *providerHealthCache) get(ctx context.Context) ([]db.ProviderHealthRollupRow, error) {
	if rows, ok := s.fresh(); ok {
		return rows, nil
	}
	result := s.flight.DoChan("", func() (any, error) {
		// A flight that finished between our miss and this call has already stored it.
		if rows, ok := s.fresh(); ok {
			return rows, nil
		}
		// Detached from the first caller's cancellation: the result serves every caller that joined
		// the flight, and a visitor leaving the page must not fail the shared load for the rest.
		loadCtx, cancel := context.WithTimeout(context.Background(), providerHealthLoadTimeout)
		defer cancel()
		rows, err := s.load(loadCtx)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.rows, s.expires = rows, s.now().Add(providerHealthCacheTTL)
		s.mu.Unlock()
		return rows, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case loaded := <-result:
		if loaded.Err != nil {
			return nil, loaded.Err
		}
		return loaded.Val.([]db.ProviderHealthRollupRow), nil
	}
}

func (s *providerHealthCache) fresh() ([]db.ProviderHealthRollupRow, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rows, s.rows != nil && s.now().Before(s.expires)
}

// providerHealth reads the provider health rollup through the cache. A handler built without one
// (tests construct statsHandlers directly) queries live.
func (h *statsHandlers) providerHealth(ctx context.Context) ([]db.ProviderHealthRollupRow, error) {
	if h.health == nil {
		return h.queries.ProviderHealthRollup(ctx)
	}
	return h.health.get(ctx)
}
