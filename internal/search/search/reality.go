package search

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/meilisearch/meilisearch-go"

	"github.com/strelov1/freehire/internal/job/jobreality"
)

const realityClassAttr = "reality.class"

// FreshExpiryPass names the marker_pass_cursors row holding when the writer last
// expired the fresh class during a blue-green setup. The edit marks no job, so the
// standby's follower repeats it at that time.
const FreshExpiryPass = "search-fresh-expiry" //nolint:gosec // a cursor name, not a credential

// expiredFresh matches the documents still marked fresh whose job is past the fresh window at now.
func expiredFresh(now time.Time) string {
	lastFresh := now.Add(-jobreality.StaleAgeDays * 24 * time.Hour)
	return Eq(realityClassAttr, jobreality.ClassFresh) + " AND " + Lte("created_ts", int(lastFresh.Unix()))
}

// ExpireFresh turns the reality class of open documents from fresh to stale once their job is
// past the fresh window (jobreality.StaleAgeDays), and returns how many were due when it began. The age
// decides it alone, so the documents are edited where they are. Sent through search_outbox instead,
// every posting was built and indexed again on its 15th day for this one word, up to half a million
// of them a day, and real changes waited behind them for days (2026-12-23).
//
// One task takes them all: each task pays the engine's fixed post-processing whatever it is given.
// Closed and duplicate documents are left alone; one that is listed again is written whole.
func (c *Client) ExpireFresh(ctx context.Context, now time.Time) (int64, error) {
	ctx = pinWriter(ctx)
	filter := expiredFresh(now)
	expired, err := c.meiliFacets(ctx, "", filter, nil)
	if err != nil {
		return 0, fmt.Errorf("search: count the documents past the fresh window: %w", err)
	}
	if expired.Total == 0 {
		return 0, nil
	}
	return expired.Total, c.retireFresh(ctx, now)
}

// RepeatFreshExpiry applies the writer's ExpireFresh of at to a standby. It does
// not count first: a standby that restarted refuses searches until it is attested.
func (c *Client) RepeatFreshExpiry(ctx context.Context, at time.Time) error {
	return c.retireFresh(ctx, at)
}

// retireFresh edits the documents ExpireFresh describes.
func (c *Client) retireFresh(ctx context.Context, now time.Time) error {
	task, err := c.facet.UpdateDocumentsByFunction(ctx, &meilisearch.UpdateDocumentByFunctionRequest{
		Filter: expiredFresh(now) + " AND " + openJobsFilter,
		Function: retireDescVectors + `doc.reality["class"] = "` + jobreality.ClassStale + `"; ` +
			"doc.reality.age_days = (" + strconv.FormatInt(now.Unix(), 10) + " - doc.created_ts) / 86400;",
	})
	if err != nil {
		return fmt.Errorf("search: expire the fresh class: %w", err)
	}
	if c.confirmWrites && !validJobTask(task) {
		return fmt.Errorf("search: invalid jobs task receipt")
	}
	return c.awaitTask(ctx, c.facet, task.TaskUID)
}

// FreshExpiry is ExpireFresh for facetd, which holds the class for its facet counts.
func FreshExpiry(now time.Time) FacetdWrite {
	return FacetdWrite{Assign: []FacetdAssign{{Filter: expiredFresh(now), Attr: realityClassAttr, Value: jobreality.ClassStale}}}
}
