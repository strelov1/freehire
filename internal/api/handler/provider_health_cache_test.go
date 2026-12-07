package handler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

// fakeProviderHealth counts loads and holds each one until release is closed, so concurrent
// callers really are in flight together. started, when set, receives once per load.
type fakeProviderHealth struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	err     error
}

func (f *fakeProviderHealth) load(ctx context.Context) ([]db.ProviderHealthRollupRow, error) {
	f.calls.Add(1)
	if f.started != nil {
		f.started <- struct{}{}
	}
	<-f.release
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	return []db.ProviderHealthRollupRow{{Provider: "greenhouse", TotalBoards: 3, HealthyBoards: 3}}, nil
}

// Every job card reads /sources, so the rollup must not run once per visitor: N concurrent
// callers inside the TTL cost one query, and the next query comes only after the TTL.
func TestProviderHealthCacheSharesOneLoadUntilExpiry(t *testing.T) {
	fake := &fakeProviderHealth{started: make(chan struct{}, 64), release: make(chan struct{})}
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	s := &providerHealthCache{load: fake.load, now: func() time.Time { return now }}

	const n = 50
	var wg, launched sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		launched.Add(1)
		go func() {
			defer wg.Done()
			launched.Done()
			rows, err := s.get(context.Background())
			if err == nil && (len(rows) != 1 || rows[0].Provider != "greenhouse") {
				err = errors.New("unexpected rows")
			}
			errs <- err
		}()
	}
	launched.Wait()
	<-fake.started
	time.Sleep(50 * time.Millisecond)
	if got := fake.calls.Load(); got != 1 {
		t.Fatalf("loads started while one was in flight = %d, want 1", got)
	}
	close(fake.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	now = now.Add(providerHealthCacheTTL - time.Second)
	if _, err := s.get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fake.calls.Load(); got != 1 {
		t.Fatalf("loads inside the TTL = %d, want 1", got)
	}

	now = now.Add(time.Second)
	if _, err := s.get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fake.calls.Load(); got != 2 {
		t.Fatalf("loads after the TTL = %d, want 2", got)
	}
}

// A failed load must not be served from the cache: the next call queries again.
func TestProviderHealthCacheDoesNotStoreFailure(t *testing.T) {
	fake := &fakeProviderHealth{release: make(chan struct{}), err: errors.New("database down")}
	close(fake.release)
	s := &providerHealthCache{load: fake.load, now: time.Now}

	if _, err := s.get(context.Background()); err == nil {
		t.Fatal("want the load error")
	}
	fake.err = nil
	rows, err := s.get(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("after recovery: rows %v, err %v", rows, err)
	}
	if got := fake.calls.Load(); got != 2 {
		t.Fatalf("loads = %d, want 2", got)
	}
}

func TestProviderHealthCacheLoadSurvivesCallerCancel(t *testing.T) {
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	cache := &providerHealthCache{
		now: time.Now,
		load: func(ctx context.Context) ([]db.ProviderHealthRollupRow, error) {
			started <- ctx
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-release:
				return []db.ProviderHealthRollupRow{{Provider: "greenhouse"}}, nil
			}
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := cache.get(ctx)
		done <- err
	}()
	loadCtx := <-started
	defer close(release)
	if _, ok := loadCtx.Deadline(); !ok {
		t.Fatal("shared rollup load has no deadline")
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled caller: got %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled caller is still waiting for the rollup")
	}
	if err := loadCtx.Err(); err != nil {
		t.Fatalf("shared rollup load cancelled with the caller: %v", err)
	}
}
