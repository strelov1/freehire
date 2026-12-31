package main

import (
	"context"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/strelov1/freehire/internal/dict/classify"
	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// titleBlocks is how many heap blocks one page of titles covers: about 30,000 rows in 80 ms on
// production.
const titleBlocks = 5000

// titleProgressEvery is how many pages of titles pass between progress lines: a few minutes.
const titleProgressEvery = 200

// titleStore is what a titles-only pass reads besides the rows themselves.
type titleStore interface {
	CountJobBlocks(ctx context.Context) (int64, error)
	ListLiveJobTitlesInBlocks(ctx context.Context, arg db.ListLiveJobTitlesInBlocksParams) ([]db.ListLiveJobTitlesInBlocksRow, error)
	ListJobsByIDs(ctx context.Context, ids []int64) ([]db.Job, error)
}

// titleReader pages the rows whose title now gives another level or category than they store.
type titleReader struct {
	worker.PageReader // the window's own reader, for its single-row fetch
	store             titleStore
	ids               []int64 // ascending
}

// newTitleReader finds those rows in one sequential read of the heap. A title is a hundredth of
// a full derivation, and by id every row costs a random read, so the ids are collected first.
//
// A row that another writer moves to a block already read is missed, unless that writer derives
// it too, as a crawl does. A second run, with no BACKFILL_DERIVE_FROM_ID, picks those up. A title
// that cannot be read stops the run: ResilientPage guards only the rows picked here.
func newTitleReader(ctx context.Context, store titleStore, live worker.PageReader, win scanWindow, concurrency int) (titleReader, error) {
	start := time.Now()
	blocks, err := store.CountJobBlocks(ctx)
	if err != nil {
		return titleReader{}, fmt.Errorf("size of jobs: %w", err)
	}
	var mu sync.Mutex
	var pages, read int
	var ids []int64
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for from := int64(0); from < blocks; from += titleBlocks {
		g.Go(func() error {
			rows, err := store.ListLiveJobTitlesInBlocks(gctx, db.ListLiveJobTitlesInBlocksParams{
				FromBlock: from, ToBlock: from + titleBlocks, ClosedSince: pgconv.Instant(win.closedSince),
			})
			if err != nil {
				return fmt.Errorf("titles from block %d: %w", from, err)
			}
			var moved []int64
			for _, r := range rows {
				if r.ID >= win.fromID && titleMoves(r.Title, r.Seniority, r.Category) {
					moved = append(moved, r.ID)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			read += len(rows)
			ids = append(ids, moved...)
			if pages++; pages%titleProgressEvery == 0 {
				log.Printf("backfill-derive: titles read up to about block %d of %d", from, blocks)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return titleReader{}, err
	}
	slices.Sort(ids)
	ids = slices.Compact(ids) // a row moved to a later block was read twice
	log.Printf("backfill-derive: %d rows to derive, out of %d titles read in %s",
		len(ids), read, time.Since(start).Round(time.Second))
	return titleReader{PageReader: live, store: store, ids: ids}, nil
}

// titleMoves reports whether the title rules alone give another level or category than stored,
// reading the title as jobderive.Derive does. A level or category that came from the
// description differs too: only the full derivation can tell it from a stale one.
func titleMoves(title, seniority, category string) bool {
	c := classify.Parse(normalize.CleanTitle(title))
	return c.Seniority != seniority || c.Category != category
}

func (r titleReader) IDs(_ context.Context, afterID int64, batchSize int32) ([]int64, error) {
	i, _ := slices.BinarySearch(r.ids, afterID+1)
	rest := r.ids[i:]
	return rest[:min(len(rest), int(batchSize))], nil
}

func (r titleReader) Batch(ctx context.Context, afterID int64, batchSize int32) ([]db.Job, error) {
	for {
		ids, err := r.IDs(ctx, afterID, batchSize)
		if err != nil || len(ids) == 0 {
			return nil, err
		}
		jobs, err := r.store.ListJobsByIDs(ctx, ids)
		if err != nil || len(jobs) > 0 {
			return jobs, err
		}
		// Every row of the page is gone (jobs_read hides a deleted vacancy). An empty page would
		// end the scan, so go on to the next one.
		afterID = ids[len(ids)-1]
	}
}
