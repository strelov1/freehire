package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSeenCache_LoadsOncePerTTLAndFoldsInRemembered(t *testing.T) {
	ctx := context.Background()
	c := newSeenCache()
	clock := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	loads := 0
	load := func(context.Context) (map[string]bool, error) {
		loads++
		return map[string]bool{"a": true}, nil
	}

	first, err := c.get(ctx, "linkedin", now, load)
	if err != nil || len(first) != 1 {
		t.Fatalf("first get = %v, %v", first, err)
	}
	c.remember("linkedin", "b", false)
	c.remember("indeed", "x", true) // no indeed entry: ignored

	first["mutated-by-caller"] = true
	second, err := c.get(ctx, "linkedin", now, load)
	if err != nil {
		t.Fatal(err)
	}
	if loads != 1 {
		t.Fatalf("loads = %d within the TTL, want 1", loads)
	}
	if _, ok := second["b"]; !ok {
		t.Error("a posting remembered after the load is missing from the next answer")
	}
	if _, ok := second["mutated-by-caller"]; ok {
		t.Error("a caller's write to its copy leaked into the cache")
	}
	if _, ok := c.entries["indeed"]; ok {
		t.Error("remember created an entry for a source never looked up")
	}

	clock = clock.Add(seenCacheTTL)
	third, err := c.get(ctx, "linkedin", now, load)
	if err != nil {
		t.Fatal(err)
	}
	if loads != 2 {
		t.Fatalf("loads = %d after the TTL, want 2", loads)
	}
	if _, ok := third["b"]; !ok {
		t.Error("a remembered posting was lost on reload")
	}
}

func TestSeenCache_FailedLoadIsNotCached(t *testing.T) {
	ctx := context.Background()
	c := newSeenCache()
	now := time.Now
	if _, err := c.get(ctx, "indeed", now, func(context.Context) (map[string]bool, error) {
		return nil, errors.New("boom")
	}); err == nil {
		t.Fatal("want the load error")
	}
	got, err := c.get(ctx, "indeed", now, func(context.Context) (map[string]bool, error) {
		return map[string]bool{"1": false}, nil
	})
	if err != nil || len(got) != 1 {
		t.Fatalf("get after a failed load = %v, %v; want a fresh load", got, err)
	}
}

func TestSeenCache_NilRemembersNothing(t *testing.T) {
	var c *seenCache
	c.remember("linkedin", "1", true) // must not panic
}

// A posting saved while the first load is still reading must survive into its answer: the
// load may have read the table before the write committed.
func TestSeenCache_RememberDuringLoadIsKept(t *testing.T) {
	c := newSeenCache()
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan map[string]bool)
	go func() {
		set, err := c.get(context.Background(), "linkedin", time.Now, func(context.Context) (map[string]bool, error) {
			close(entered)
			<-release
			return map[string]bool{"a": true}, nil
		})
		if err != nil {
			t.Error(err)
		}
		done <- set
	}()
	<-entered
	c.remember("linkedin", "b", false)
	close(release)
	if set := <-done; len(set) != 2 {
		t.Fatalf("set = %v; want the load plus the posting remembered during it", set)
	}
}
