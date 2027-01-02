package certifications

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/search/search"
)

type spySearcher struct{ got search.SearchParams }

func (s *spySearcher) Search(_ context.Context, p search.SearchParams) (search.SearchResult, error) {
	s.got = p
	return search.SearchResult{Total: 42}, nil
}

func TestCounterSearchesWhatTheLinkOpens(t *testing.T) {
	spy := &spySearcher{}
	n, err := NewCounter(spy).Count(context.Background(), "CISSP")
	if err != nil || n != 42 {
		t.Fatalf("Count = %d, %v", n, err)
	}
	if spy.got.Query != `"CISSP"` || spy.got.Filter != nil || spy.got.LiteralQuery || spy.got.QFields != nil {
		t.Errorf("searched %+v", spy.got)
	}
}
