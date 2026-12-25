package main

import (
	"context"
	"maps"
	"sync"
	"time"
)

// seenCacheTTL is how long one run reuses a provider-wide seen-set before reading it again.
// The re-read lets the withholding rules (hydration retry, body refresh) move on inside a long
// run; ingest runs are capped at an hour, so a run reads each set a few times at most.
const seenCacheTTL = 20 * time.Minute

// seenCache holds the provider-wide seen-sets of one run (LinkedIn, Indeed, Cerulean and other
// boardless lookups), so the run reads each once rather than once per board. The read is the
// provider's whole catalogue: on LinkedIn ~590k rows and a job_activity probe each, ~30s and
// ~460MB from disk, and the roster crawl asked for it on every one of its ~2.5k boards.
//
// A posting the run writes or reads after the load is remembered and folded into every later
// answer, so a posting one board just hydrated is not bought again on the next board that lists
// it, which is what the per-board read used to guarantee.
type seenCache struct {
	mu      sync.Mutex
	entries map[string]*seenCacheEntry
}

type seenCacheEntry struct {
	// loadMu serializes loads, so concurrent boards share one read instead of racing three.
	loadMu sync.Mutex
	// mu guards the fields below; it is never held across a query, so a save never waits on a load.
	mu     sync.Mutex
	set    map[string]bool
	loaded time.Time
	// recent is every posting remembered since the entry was made, re-applied over each fresh
	// load: a write that landed while a load was in flight may be missing from what it read.
	recent map[string]bool
}

func newSeenCache() *seenCache {
	return &seenCache{entries: map[string]*seenCacheEntry{}}
}

func (c *seenCache) entry(source string) *seenCacheEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[source]
	if e == nil {
		e = &seenCacheEntry{recent: map[string]bool{}}
		c.entries[source] = e
	}
	return e
}

// get returns the cached set for source, loading it when absent or older than seenCacheTTL.
// The caller owns the returned map: it is a copy, so later remembers never race its reads.
// A failed load caches nothing; the next board tries again.
func (c *seenCache) get(ctx context.Context, source string, now func() time.Time, load func(context.Context) (map[string]bool, error)) (map[string]bool, error) {
	e := c.entry(source)
	e.loadMu.Lock()
	defer e.loadMu.Unlock()

	e.mu.Lock()
	fresh := e.set != nil && now().Sub(e.loaded) < seenCacheTTL
	if fresh {
		out := maps.Clone(e.set)
		e.mu.Unlock()
		return out, nil
	}
	e.mu.Unlock()

	started := now()
	set, err := load(ctx)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	maps.Copy(set, e.recent)
	e.set, e.loaded = set, started
	return maps.Clone(set), nil
}

// remember adds a posting the run has just stored (or, for LinkedIn, read as non-native) to the
// source's cached set. A source the run never looked up provider-wide has no entry and is left
// alone, so board-scoped providers pay nothing. A nil cache remembers nothing.
func (c *seenCache) remember(source, externalID string, isTech bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	e := c.entries[source]
	c.mu.Unlock()
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recent[externalID] = isTech
	if e.set != nil {
		e.set[externalID] = isTech
	}
}
