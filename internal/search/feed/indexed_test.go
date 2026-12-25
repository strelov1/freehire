package feed

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/search/search"
)

type indexStub struct {
	hits []search.JobDocument
	err  error
	got  search.SearchParams
}

func (s *indexStub) Search(_ context.Context, p search.SearchParams) (search.SearchResult, error) {
	s.got = p
	return search.SearchResult{Hits: s.hits}, s.err
}

func TestIndexedUpTo(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for name, tc := range map[string]struct {
		hits []search.JobDocument
		want int64
	}{
		"the newest indexed job":              {hits: []search.JobDocument{{CreatedTS: now.Unix() - 3000}}, want: now.Unix() - 3000},
		"an index with no jobs":               {want: now.Unix() - 1},
		"a job created in the current second": {hits: []search.JobDocument{{CreatedTS: now.Unix()}}, want: now.Unix() - 1},
	} {
		t.Run(name, func(t *testing.T) {
			index := &indexStub{hits: tc.hits}
			got, err := IndexedUpTo(context.Background(), index, now)
			if err != nil || got != tc.want {
				t.Errorf("IndexedUpTo() = %d, %v; want %d", got, err, tc.want)
			}
			if !slices.Equal(index.got.Sort, []string{"created_at:desc"}) || index.got.Limit != 1 || index.got.Filter != nil {
				t.Errorf("asked for %#v, want the one newest job of the whole index", index.got)
			}
		})
	}
}

func TestIndexedUpTo_ReportsAFailedSearch(t *testing.T) {
	if _, err := IndexedUpTo(context.Background(), &indexStub{err: search.ErrBusy}, time.Now()); !errors.Is(err, search.ErrBusy) {
		t.Errorf("err = %v, want search.ErrBusy", err)
	}
}
