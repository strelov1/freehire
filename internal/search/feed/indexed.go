package feed

import (
	"context"
	"fmt"
	"time"

	"github.com/strelov1/freehire/internal/search/search"
)

type jobsIndex interface {
	Search(context.Context, search.SearchParams) (search.SearchResult, error)
}

// IndexedUpTo is how far the search index has got, in Unix seconds: when the newest job it
// holds was created. The drain takes the freshest postings first, so nearly every job created
// before that is in the index too, while the last hour or so is still queued.
//
// The queue cannot say this. It always holds some job created a day ago: an old posting found
// today drains last, and an indexed job is queued again when it changes. A cutoff below its
// oldest entry hid 114,000 jobs that search already had (2026-12-25).
//
// shortcut: a link import writes its job past the queue, which moves the cutoff ahead of the
// queued ones until the next wave lands. It happens a few times a week, and a job that misses
// the new phase that way still opens in the rest.
func IndexedUpTo(ctx context.Context, index jobsIndex, now time.Time) (int64, error) {
	res, err := index.Search(ctx, search.SearchParams{Sort: []string{"created_at:desc"}, Limit: 1})
	if err != nil {
		return 0, fmt.Errorf("feed: newest indexed job: %w", err)
	}
	if len(res.Hits) == 0 {
		return 0, nil // an empty index has got nowhere: every job it gets later is new
	}
	return min(res.Hits[0].CreatedTS, now.Unix()-1), nil // the current second can still gain jobs
}
