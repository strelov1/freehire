//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/feed"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// Matches opens at the newest job in the index (feed.IndexedUpTo). An old posting found earlier
// the same day drains last, and must not hold that cutoff behind the jobs already indexed.
func TestIntegration_MatchesCutoffFollowsTheIndexNotTheQueue(t *testing.T) {
	ctx := context.Background()
	meiliURL, key := startMeili(t)
	pool := testdb.Pool(t)

	client := search.NewClient(meiliURL, key)
	if err := client.EnsureIndex(ctx); err != nil {
		t.Fatalf("EnsureIndex: %v", err)
	}
	now := time.Now().Truncate(time.Second)
	seed := func(ext string, created, posted time.Time) int64 {
		id := seedJob(t, pool, ext, "Engineer "+ext, "acme", "fp-"+ext, []string{}, nil)
		if _, err := pool.Exec(ctx, `UPDATE jobs SET created_at = $2, posted_at = $3 WHERE id = $1`, id, created, posted); err != nil {
			t.Fatalf("date job %s: %v", ext, err)
		}
		enqueue(t, pool, id)
		return id
	}
	oldID := seed("old-posting", now.Add(-20*time.Hour), now.AddDate(0, 0, -40))
	freshAt := now.Add(-2 * time.Hour)
	freshID := seed("fresh-posting", freshAt, now.Add(-3*time.Hour))

	runner := searchdrain.Runner{Store: newDBStore(pool), Indexer: searchIndexer{client: client, q: db.New(pool)}}
	if _, err := runner.Run(ctx, searchdrain.RunOptions{BatchSize: 1, MaxPerRun: 1, LeaseSeconds: 180, MaxAttempts: 3}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	freshIndexed, _ := meiliDoc(t, meiliURL, key, freshID)
	oldIndexed, _ := meiliDoc(t, meiliURL, key, oldID)
	if !freshIndexed || oldIndexed {
		t.Fatalf("fresh posting indexed = %v, old posting indexed = %v; the drain takes the freshest first", freshIndexed, oldIndexed)
	}
	if got, err := feed.IndexedUpTo(ctx, client, now); err != nil || got != freshAt.Unix() {
		t.Errorf("IndexedUpTo() = %d, %v; want %d, the fresh posting", got, err, freshAt.Unix())
	}
}
