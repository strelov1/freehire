package search

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/meilisearch/meilisearch-go"
	"github.com/strelov1/freehire/internal/platform/json"
)

// Rebuild is a fresh-index build session for a full reindex. Documents stream into a
// throwaway index (Push does not wait, so Meilisearch auto-batches the tasks); Promote
// then waits, swaps it over the live index and drops the old one. Search serves the live
// index untouched until that single swap.
type Rebuild struct {
	c          *Client
	liveUID    string
	rebuildUID string
	pk         string
	mirror     *Rebuild // Only company and suggestion rebuilds can have a mirror.
	settings   *meilisearch.Settings
	rebuild    meilisearch.IndexManager
	tasks      []int64
}

// Creating an existing index and deleting an absent one are idempotent.
// A canceled deletion must not let stale documents survive the next build.
func indexReceipt(task *meilisearch.Task, id int64, index string, allowedFailure meilisearch.APIErrCode) bool {
	return id > 0 && task != nil && task.UID == id && task.IndexUID == index &&
		(task.Status == meilisearch.TaskStatusSucceeded ||
			(task.Status == meilisearch.TaskStatusFailed && task.Error.Code == allowedFailure))
}

// RebuildSizes reads the two sizes that decide whether a full rebuild of the jobs index fits on the disk. live is
// what the live index uses, not counting the free pages in its file: about the data the rebuild writes a second
// time. leftover is the file of a rebuild index a killed run left behind. Each is zero while there is no such index.
func (c *Client) RebuildSizes(ctx context.Context) (live, leftover uint64, err error) {
	stats, err := c.manager.GetStats(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("search: stats: %w", err)
	}
	if index, ok := stats.Indexes[facetIndexUID]; ok {
		used, ok := index.UsedIndexSize.(float64)
		if !ok {
			return 0, 0, fmt.Errorf("search: stats of %s carry no usedIndexSize (got %v)", facetIndexUID, index.UsedIndexSize)
		}
		live = uint64(used)
	}
	if file, ok := stats.Indexes[facetRebuildUID].IndexSize.(float64); ok {
		leftover = uint64(file)
	}
	return live, leftover, nil
}

// NewFacetRebuild starts a full rebuild of the facet/keyword production index.
func (c *Client) NewFacetRebuild() *Rebuild {
	return &Rebuild{c: c, liveUID: facetIndexUID, pk: primaryKey, rebuildUID: facetRebuildUID, settings: facetSettings()}
}

// Prepare creates an empty rebuild index with this pass's settings. It also ensures the
// live index exists, because the swap needs both (on a first run it is created empty).
func (r *Rebuild) Prepare(ctx context.Context) error {
	if err := r.c.createIndex(ctx, r.c.manager.Index(r.liveUID), r.liveUID, r.pk); err != nil {
		return err
	}
	// Drop a leftover from an aborted run so the build starts empty.
	if err := r.c.dropIndex(ctx, r.rebuildUID); err != nil {
		return err
	}
	r.rebuild = r.c.manager.Index(r.rebuildUID)
	// ensure() clears inherited embedders first, so the index carries exactly the
	// embedders these settings declare.
	if err := r.c.ensure(ctx, r.rebuild, r.rebuildUID, r.pk, r.settings); err != nil {
		return err
	}
	if r.mirror != nil {
		return r.mirror.Prepare(ctx)
	}
	return nil
}

// Push enqueues a batch without waiting; Promote awaits the kept task uids.
func (r *Rebuild) Push(ctx context.Context, docs []JobDocument) error {
	parts, err := ndjsonParts(docs, maxPushBytes)
	if err != nil {
		return err
	}
	pk := primaryKey
	for _, part := range parts {
		task, err := r.rebuild.AddDocumentsNdjson(ctx, part, &meilisearch.DocumentOptions{PrimaryKey: &pk})
		if err != nil {
			return fmt.Errorf("search: rebuild push: %w", err)
		}
		// SearchDB answers when it is done with a batch. Meilisearch has only queued it.
		if task.Status == meilisearch.TaskStatusFailed {
			return fmt.Errorf("search: rebuild push: task %d failed", task.TaskUID)
		}
		r.tasks = append(r.tasks, task.TaskUID)
	}
	return nil
}

// Promote waits for every enqueued batch, swaps the rebuild index over the live one and
// drops the old data.
func (r *Rebuild) Promote(ctx context.Context) error {
	// Neither live index changes until both staging indexes have accepted
	// every batch. The swaps are independent, so a failed second swap still
	// requires a new run before readers can switch.
	if err := r.Wait(ctx); err != nil {
		return err
	}
	if r.mirror != nil {
		if err := r.mirror.Wait(ctx); err != nil {
			return fmt.Errorf("rollback %s staging: %w", r.liveUID, err)
		}
	}
	if err := r.c.swapIndexes(ctx, r.liveUID, r.rebuildUID); err != nil {
		return err
	}
	if r.mirror != nil {
		if err := r.mirror.c.swapIndexes(ctx, r.liveUID, r.rebuildUID); err != nil {
			return fmt.Errorf("primary %s published, rollback promotion failed: %w", r.liveUID, err)
		}
	}
	return r.Cleanup(ctx)
}

// Wait blocks until the engine has accepted every pushed batch. It swaps nothing.
func (r *Rebuild) Wait(ctx context.Context) error {
	for _, uid := range r.tasks {
		if err := r.c.awaitIndexTask(ctx, r.rebuild, uid, r.rebuildUID); err != nil {
			return err
		}
	}
	return nil
}

// Cleanup drops the rebuild index, tolerating its absence. Deferred so a run that aborts
// before Promote leaves no orphan index eating disk. Idempotent.
func (r *Rebuild) Cleanup(ctx context.Context) error {
	if r.mirror == nil {
		return r.dropStaging(ctx)
	}
	// Both engines share the cleanup deadline. A stalled primary must not
	// consume the mirror's opportunity to reclaim its staging index.
	done := make(chan error, 1)
	go func() { done <- r.mirror.dropStaging(ctx) }()
	return errors.Join(r.dropStaging(ctx), <-done)
}

func (r *Rebuild) dropStaging(ctx context.Context) error {
	if r.rebuild == nil {
		return nil
	}
	if err := r.c.dropIndex(ctx, r.rebuildUID); err != nil {
		return err
	}
	r.rebuild = nil
	return nil
}

// swapIndexes atomically swaps two indexes and waits for the task. It calls
// POST /swap-indexes directly: the pinned meilisearch-go always sends a `rename` field
// that engine v1.13 rejects.
func (c *Client) swapIndexes(ctx context.Context, a, b string) error {
	payload := []map[string][]string{{"indexes": {a, b}}}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("search: marshal swap: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/swap-indexes", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("search: swap request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	client := rawClient
	if SearchDBEnabled() {
		// SearchDB builds the replacement generation before acknowledging a swap.
		client = &http.Client{Timeout: 30 * time.Minute, Transport: rolloutTransport{http.DefaultTransport},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("search: swap indexes: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("search: swap indexes: unexpected status %d", resp.StatusCode)
	}
	var task struct {
		TaskUID int64 `json:"taskUid"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		return fmt.Errorf("search: decode swap task: %w", err)
	}
	return c.awaitManagerTask(ctx, task.TaskUID)
}
