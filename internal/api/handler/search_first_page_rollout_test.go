package handler

import (
	"context"
	"errors"
	"testing"
	"time"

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
