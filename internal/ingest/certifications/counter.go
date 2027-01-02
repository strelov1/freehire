package certifications

import (
	"context"
	"net/url"

	"github.com/strelov1/freehire/internal/search/search"
)

// Searcher is the part of *search.Client a count needs.
type Searcher interface {
	Search(ctx context.Context, p search.SearchParams) (search.SearchResult, error)
}

type searchCounter struct{ searcher Searcher }

// NewCounter counts a phrase the way the jobs page does for /jobs?q="<phrase>", so the
// number shown is the number the link opens.
func NewCounter(s Searcher) Counter { return searchCounter{searcher: s} }

// Query is the search text of a phrase, as the count and the link both send it.
func Query(phrase string) string { return `"` + phrase + `"` }

func (c searchCounter) Count(ctx context.Context, phrase string) (int64, error) {
	q := Query(phrase)
	res, err := c.searcher.Search(ctx, search.SearchParams{
		Query:  q,
		Filter: search.FilterFromValues(url.Values{"q": {q}}),
		Limit:  1,
	})
	if err != nil {
		return 0, err
	}
	return res.Total, nil
}
