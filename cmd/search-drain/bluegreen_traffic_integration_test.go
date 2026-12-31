//go:build integration

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	mrand "math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// Reads that run through every step of the rehearsal.

// traffic reads through the gateway over HTTP and the binary protocol until
// stopped, and fails the test if a settled removal ever shows again.
type traffic struct {
	b        *blueGreen
	cancel   context.CancelFunc
	done     sync.WaitGroup
	once     sync.Once
	mu       sync.Mutex
	removed  map[int64]bool
	answers  map[string]int
	failures []string
	latency  []time.Duration
}

func (b *blueGreen) startTraffic() *traffic {
	ctx, cancel := context.WithCancel(b.ctx)
	t := &traffic{b: b, cancel: cancel, removed: map[int64]bool{}, answers: map[string]int{}}
	native := b.nativeClient()
	queries := []string{"", "Engineer", "Data", "Engineer canary", "nothing-matches-this"}
	for worker := range 3 {
		t.done.Add(1)
		go func() {
			defer t.done.Done()
			for ctx.Err() == nil {
				t.mu.Lock()
				settled := maps.Clone(t.removed)
				t.mu.Unlock()
				query := queries[mrand.IntN(len(queries))] //nolint:gosec // which query a reader asks needs no secrecy
				start := time.Now()
				var release string
				var ids []int64
				var err error
				if worker == 2 {
					var reply search.SearchResult
					reply, err = native.Search(ctx, search.SearchParams{Query: query, Limit: 200})
					release = "native"
					for _, hit := range reply.Hits {
						ids = append(ids, hit.ID)
					}
				} else {
					var resp answered
					var data []byte
					resp, data, err = b.gatewayRequestContext(ctx, searchBody(query))
					if err == nil && resp.StatusCode != http.StatusOK {
						err = fmt.Errorf("status %d %s", resp.StatusCode, bytes.TrimSpace(data))
					}
					if err == nil {
						release = resp.Header.Get(rollout.ReleaseHeader)
						ids, err = hitIDs(data)
					}
				}
				took := time.Since(start)
				if ctx.Err() != nil {
					return
				}
				t.mu.Lock()
				t.latency = append(t.latency, took)
				if err != nil {
					t.failures = append(t.failures, fmt.Sprintf("%s: %v", time.Now().Format("15:04:05.000"), err))
				} else {
					t.answers[release]++
					for _, id := range ids {
						// A job reopened while this read was in flight may show.
						if settled[id] && t.removed[id] {
							t.failures = append(t.failures, fmt.Sprintf("removed job %d shown by %s", id, release))
						}
					}
				}
				t.mu.Unlock()
				time.Sleep(5 * time.Millisecond)
			}
		}()
	}
	return t
}

func (b *blueGreen) gatewayRequestContext(ctx context.Context, body string) (answered, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.gatewayURL+"/indexes/jobs/search", strings.NewReader(body))
	if err != nil {
		return answered{}, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.gatewayKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return answered{}, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	return answered{resp.StatusCode, resp.Header}, data, err
}

// revive forgets a removal before its job reopens. Reads already in flight
// snapshotted the list, so give them time to finish.
func (t *traffic) revive(id int64) {
	t.mu.Lock()
	delete(t.removed, id)
	t.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
}

// gone records removals both engines have applied; they must never show again.
func (t *traffic) gone(ids ...int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range ids {
		t.removed[id] = true
	}
}

func (t *traffic) stop() {
	t.once.Do(func() {
		t.cancel()
		t.done.Wait()
	})
}

func (t *traffic) report() {
	t.mu.Lock()
	defer t.mu.Unlock()
	slices.Sort(t.latency)
	quantile := func(q float64) time.Duration {
		if len(t.latency) == 0 {
			return 0
		}
		return t.latency[min(int(q*float64(len(t.latency))), len(t.latency)-1)]
	}
	t.b.t.Logf("traffic: %d reads, answers %v, %d failures, p50 %s p95 %s p99 %s max %s",
		len(t.latency), t.answers, len(t.failures), quantile(0.5), quantile(0.95), quantile(0.99), quantile(1))
	if len(t.failures) != 0 {
		t.b.t.Fatalf("reads failed: %s", strings.Join(t.failures[:min(len(t.failures), 10)], "\n"))
	}
}
