package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/cache"
	"github.com/strelov1/freehire/internal/search/search"
)

// blockingSearcher holds every search until release closes.
type blockingSearcher struct{ started, release chan struct{} }

func (s *blockingSearcher) Search(context.Context, search.SearchParams) (search.SearchResult, error) {
	s.started <- struct{}{}
	<-s.release
	return search.SearchResult{}, nil
}

func TestFirstPageLoadOfAnUnknownGenerationIsNotShared(t *testing.T) {
	// Nothing listens on port 1, so the generation stays unknown.
	t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", "http://127.0.0.1:1/rollout")
	page := &firstSearchPage{visible: func(_ context.Context, ids []int64) ([]int64, error) { return ids, nil }}
	params := search.SearchParams{Limit: defaultLimit}
	earlier := &blockingSearcher{started: make(chan struct{}, 1), release: make(chan struct{})}
	defer close(earlier.release)
	go func() { _, _ = page.search(context.Background(), earlier, params) }()
	select {
	case <-earlier.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the earlier load never started")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := page.search(ctx, &fakeSearcher{res: search.SearchResult{Total: 7}}, params)
	if err != nil || result.Total != 7 {
		t.Fatalf("a later request got %d, %v: it joined the earlier load", result.Total, err)
	}
}

func TestFirstPageSnapshotOfAnUnknownGenerationIsNotReused(t *testing.T) {
	// Nothing listens on port 1, so the generation stays unknown.
	t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", "http://127.0.0.1:1/rollout")
	idx := &fakeSearcher{res: search.SearchResult{Hits: []search.JobDocument{{ID: 1}}, Total: 1}}
	page := &firstSearchPage{visible: func(_ context.Context, ids []int64) ([]int64, error) { return ids, nil }}
	params := search.SearchParams{Limit: defaultLimit}
	if _, err := page.search(t.Context(), idx, params); err != nil {
		t.Fatalf("warm search: %v", err)
	}
	idx.err = search.ErrBusy
	if result, err := page.search(t.Context(), idx, params); !errors.Is(err, search.ErrBusy) {
		t.Fatalf("a snapshot of an unknown generation answered %v, %v", result.Hits, err)
	}
}

// A standby can lose and regain eligibility without a routing change. Both
// caches must follow the complete generation, including the eligibility suffix.
func TestRolloutCachesFollowStandbyHealth(t *testing.T) {
	var generation atomic.Int64
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"generation":"3.100.1.0.gateway.%d"}`, generation.Load())
	}))
	defer gateway.Close()
	t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", gateway.URL+"/rollout")
	ctx := t.Context()
	page := &firstSearchPage{}
	params := search.SearchParams{Limit: defaultLimit}
	facets := cache.NewMemory()
	filters := search.FacetParams{Query: "heartbeat", Facets: []string{"seniority"}}
	for _, step := range []int64{1, 2, 3} { // healthy, expired, recovered
		generation.Store(step)
		if step > 1 {
			_, err := page.search(ctx, &fakeSearcher{err: search.ErrBusy}, params)
			if !errors.Is(err, search.ErrBusy) {
				t.Fatalf("generation %d served an older first page on overload: %v", step, err)
			}
		}
		want := step * 10
		idx := &fakeSearcher{res: search.SearchResult{Total: want}}
		counter := &fakeFacetCounter{res: search.FacetResult{Total: want}}
		for range 2 {
			if got, err := page.search(ctx, idx, params); err != nil || got.Total != want {
				t.Fatalf("generation %d first page: got %d, %v, want %d", step, got.Total, err, want)
			}
			if got, err := cachedFacetCounts(ctx, counter, facets, filters); err != nil || got.Total != want {
				t.Fatalf("generation %d facets: got %d, %v, want %d", step, got.Total, err, want)
			}
			idx.res.Total = -1
			counter.res.Total = -1
		}
		if counter.calls != 1 {
			t.Fatalf("generation %d fetched facets %d times", step, counter.calls)
		}
	}
}
