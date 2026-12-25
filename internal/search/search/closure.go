package search

import (
	"context"
	"slices"
)

// openJobsFilter also accepts legacy documents that have no visibility markers.
const openJobsFilter = "NOT is_closed = true AND NOT is_duplicate = true"

// CloseJobs is Async.CloseJobs with the wait.
func (c *Client) CloseJobs(ctx context.Context, ids []int64) error {
	a := c.Async()
	return a.settle(ctx, a.CloseJobs(ctx, ids))
}

// MarkDuplicateJobs is Async.MarkDuplicateJobs with the wait.
func (c *Client) MarkDuplicateJobs(ctx context.Context, ids []int64) error {
	a := c.Async()
	return a.settle(ctx, a.MarkDuplicateJobs(ctx, ids))
}

// retireDescVectors drops the stale `_vectors.desc` chunk vectors of the retired desc
// embedder. The engine caps a document at 10,000 array elements, so a long description
// made the whole task fail with "Size of array/BLOB too large". The skill vector is
// untouched. The key is overwritten with unit first because `remove` alone trips the
// same guard on its own return value.
const retireDescVectors = `if "_vectors" in doc { doc._vectors.desc = (); doc._vectors.remove("desc"); } `

// withOpenJobs adds the open-jobs predicate to filter; see AndFragment.
func withOpenJobs(filter any) any { return AndFragment(filter, openJobsFilter) }

// AndFragment ANDs a filter fragment onto filter without changing the caller's AND/OR groups
// or mutating a filter shared by concurrent requests.
func AndFragment(filter any, frag string) any {
	switch f := filter.(type) {
	case nil:
		return frag
	case string:
		if f == "" {
			return frag
		}
		return "(" + f + ") AND " + frag
	case [][]string:
		return append(slices.Clone(f), []string{frag})
	case []string:
		return append(slices.Clone(f), frag)
	case []any:
		return append(slices.Clone(f), frag)
	default:
		// Keep an unsupported shape so the engine rejects it instead of dropping constraints.
		return []any{filter, frag}
	}
}
