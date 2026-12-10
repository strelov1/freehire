package facetidx

import (
	"sync"

	"github.com/RoaringBitmap/roaring/v2"
)

// evalCacheMaxBytes bounds the keys and bitmaps one generation's cache holds. A dense bitmap over the
// catalogue is about 1 MB, so this keeps a few hundred filter elements.
const evalCacheMaxBytes = 256 << 20

// evalEntryOverhead approximates an entry's map slot, evalEntry and channel.
const evalEntryOverhead = 128

// evalCache memoises the bitmap of each top-level filter element (a fragment or an OR group)
// for ONE generation. The API answers a page's disjunctive facets as one total plus one call
// per facet, all at once, each with the page filter minus one group; without this every call
// re-evaluated the same groups (a 50-skill OR, a date range) side by side, and the page timed
// out on CPU it spent on duplicates. Concurrent callers of the same element wait for the one
// evaluation instead of repeating it.
//
// A generation's answers never change, so an entry is valid for as long as the Index holding
// the cache is: a batch builds the next Index with a fresh cache (apply). Cached bitmaps are
// shared between requests and must never be modified; every reader combines them into new
// ones (roaring.And/Or/AndNot).
type evalCache struct {
	mu    sync.Mutex
	m     map[string]*evalEntry
	bytes uint64
}

type evalEntry struct {
	done   chan struct{}
	bm     *roaring.Bitmap
	err    error
	cached bool // guarded by evalCache.mu
}

func newEvalCache() *evalCache { return &evalCache{m: map[string]*evalEntry{}} }

// get returns the bitmap under key, computing it with eval once. A failed evaluation is not
// kept: its waiters get the error, the next caller tries again. A nil cache evaluates directly.
func (c *evalCache) get(key string, eval func() (*roaring.Bitmap, error)) (*roaring.Bitmap, error) {
	if c == nil {
		return eval()
	}
	c.mu.Lock()
	if e, ok := c.m[key]; ok {
		c.mu.Unlock()
		<-e.done
		return e.bm, e.err
	}
	e := &evalEntry{done: make(chan struct{})}
	c.m[key] = e
	c.mu.Unlock()

	e.bm, e.err = eval()
	close(e.done)

	c.mu.Lock()
	defer c.mu.Unlock()
	if e.err != nil {
		delete(c.m, key)
		return e.bm, e.err
	}
	// The key counts too: a filter of long values that match nothing has a tiny bitmap.
	size := e.bm.GetSizeInBytes() + uint64(len(key)) + evalEntryOverhead
	if size > evalCacheMaxBytes {
		delete(c.m, key) // larger than the whole budget: answer it, keep nothing
		return e.bm, e.err
	}
	if c.bytes+size > evalCacheMaxBytes {
		// Full: start over rather than track recency. A page's elements are evaluated within
		// milliseconds of each other, so the entries worth keeping are the newest anyway.
		pending := make(map[string]*evalEntry)
		for key, entry := range c.m {
			if !entry.cached {
				pending[key] = entry
			}
		}
		c.m = pending
		c.bytes = 0
	}
	e.cached = true
	c.bytes += size
	return e.bm, e.err
}
