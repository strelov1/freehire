package search

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/meilisearch/meilisearch-go"
)

// Async hands writes of the live index to the engine without waiting for it to apply them. The
// engine applies writes in the order it got them, so a caller can prepare the next ones meanwhile;
// Wait waits for every write accepted so far. The Client methods of the same names are these with
// the wait. Not safe for concurrent use.
type Async struct {
	c       *Client
	tasks   []int64
	invalid bool
}

// Async starts an empty run of writes.
func (c *Client) Async() *Async { return &Async{c: c} }

func validJobTask(task *meilisearch.TaskInfo) bool {
	return task != nil && task.TaskUID > 0 && task.IndexUID == facetIndexUID &&
		(task.Status == meilisearch.TaskStatusEnqueued || task.Status == meilisearch.TaskStatusProcessing || task.Status == meilisearch.TaskStatusSucceeded)
}

// SearchDB reports success here only after committing the write.
func (a *Async) trackTask(task *meilisearch.TaskInfo) {
	if a.c.confirmWrites {
		// The pilot requires a pre-existing jobs index. Task zero cannot be
		// its next write. A missing UID must never acknowledge an old task.
		if !validJobTask(task) {
			a.invalid = true
			return
		}
		a.tasks = append(a.tasks, task.TaskUID)
		return
	}
	if SearchDBEnabled() && task.Status == meilisearch.TaskStatusSucceeded {
		return
	}
	a.tasks = append(a.tasks, task.TaskUID)
}

// Wait blocks until the engine is through with every accepted write, and returns the first failure.
func (a *Async) Wait(ctx context.Context) error {
	var firstErr error
	if a.invalid {
		firstErr = fmt.Errorf("search: invalid jobs task receipt")
	}
	for _, uid := range a.tasks {
		if err := a.c.awaitTask(ctx, a.c.facet, uid); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// settle waits for the writes accepted before err too: a call that failed halfway must not return
// while the engine still works on its first half.
func (a *Async) settle(ctx context.Context, err error) error {
	if waitErr := a.Wait(ctx); err == nil {
		err = waitErr
	}
	return err
}

// IndexJobs replaces complete documents in the facet index by primary key. Every
// producer supplies the full projection and both vector keys. Replacement clears
// omitted facets after an edit; a partial update would retain their old values.
func (a *Async) IndexJobs(ctx context.Context, docs []JobDocument) error {
	docs, err := a.c.liveJobVectors(ctx, docs)
	if err != nil {
		return err
	}
	parts, err := ndjsonParts(docs, maxPushBytes)
	if err != nil {
		return err
	}
	pk := primaryKey
	for _, part := range parts {
		task, err := a.c.facet.AddDocumentsNdjson(ctx, part, &meilisearch.DocumentOptions{PrimaryKey: &pk})
		if err != nil {
			return fmt.Errorf("search: index documents: %w", err)
		}
		a.trackTask(task)
	}
	return nil
}

// CloseJobs marks existing documents closed, keeping their text and vectors. Unlike a
// partial-document upsert it cannot create skeletal documents for jobs never indexed.
// Needs the engine's edit-documents-by-function feature enabled.
func (a *Async) CloseJobs(ctx context.Context, ids []int64) error {
	closedTS := strconv.FormatInt(time.Now().Unix(), 10)
	return a.markJobs(ctx, ids, "is_closed", "doc.closed_ts = "+closedTS+"; ")
}

// MarkDuplicateJobs hides existing copies without replacing their text or vectors.
func (a *Async) MarkDuplicateJobs(ctx context.Context, ids []int64) error {
	return a.markJobs(ctx, ids, "is_duplicate", "")
}

// markJobs sets marker on existing documents. Each marker has its own idempotency guard
// (a closed duplicate still needs both), so the public-search predicate cannot gate it.
func (a *Async) markJobs(ctx context.Context, ids []int64, marker, extraFields string) error {
	if len(ids) == 0 {
		return nil
	}
	task, err := a.c.facet.UpdateDocumentsByFunction(ctx, &meilisearch.UpdateDocumentByFunctionRequest{
		Filter:   "(" + In("id", ids) + ") AND NOT " + marker + " = true",
		Function: retireDescVectors + extraFields + "doc." + marker + " = true;",
	})
	if err != nil {
		return fmt.Errorf("search: update %s status: %w", marker, err)
	}
	a.trackTask(task)
	return nil
}

// DeleteJobs physically removes private or missing jobs from the facet index.
// Closed and duplicate public jobs use visibility markers instead. Deleting an
// id that is not indexed is a no-op, keeping retries idempotent.
func (a *Async) DeleteJobs(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = strconv.FormatInt(id, 10)
	}
	task, err := a.c.facet.DeleteDocuments(ctx, keys, nil)
	if err != nil {
		return fmt.Errorf("search: delete documents: %w", err)
	}
	a.trackTask(task)
	return nil
}
