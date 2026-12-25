package search

import (
	"context"
	"fmt"
	"strconv"

	"github.com/meilisearch/meilisearch-go"

	"github.com/strelov1/freehire/internal/job/jobview"
)

// JobViewsByID reads the served shape of the given jobs from the live index, keyed by
// job id. A job is absent from the map when it has no document or only one that is marked
// closed or duplicate, which no reader is served. Used by cmd/serve-probe.
func (c *Client) JobViewsByID(ctx context.Context, ids []int64) (map[int64]jobview.Job, error) {
	if len(ids) == 0 {
		return map[int64]jobview.Job{}, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = strconv.FormatInt(id, 10)
	}
	var resp meilisearch.DocumentsResult
	q := &meilisearch.DocumentsQuery{Ids: keys, Limit: int64(len(ids))}
	if err := c.facet.GetDocuments(ctx, q, &resp); err != nil {
		return nil, fmt.Errorf("search: documents by id: %w", err)
	}
	var docs []JobDocument
	if err := resp.Results.DecodeInto(&docs); err != nil {
		return nil, fmt.Errorf("search: documents by id: decode: %w", err)
	}
	out := make(map[int64]jobview.Job, len(docs))
	for _, d := range docs {
		if d.IsClosed || d.IsDuplicate {
			continue
		}
		out[d.ID] = d.Job
	}
	return out, nil
}
