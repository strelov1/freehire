//go:build integration

package main

import (
	"context"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// A crawler that changes a posting while its wave is in flight meets the entry the wave holds and
// queues nothing of its own. The next drain must bring the change to search all the same.
func TestIntegration_DrainIndexesAChangeMadeWhileItsWaveIsIndexed(t *testing.T) {
	ctx := context.Background()
	meiliURL, key := startMeili(t)
	pool := testdb.Pool(t)
	q := db.New(pool)

	client := search.NewClient(meiliURL, key)
	if err := client.EnsureIndex(ctx); err != nil {
		t.Fatalf("EnsureIndex: %v", err)
	}
	id := seedJob(t, pool, "renamed", "Platform Engineer", "acme", "fp-renamed", []string{"Lisbon"}, nil)
	enqueue(t, pool, id)
	rename := sync.OnceFunc(func() {
		if _, err := pool.Exec(ctx, "UPDATE jobs SET title = 'Data Engineer', updated_at = now() WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
		enqueue(t, pool, id)
	})
	indexer := afterHandover{searchIndexer: searchIndexer{client: client, q: q}, job: id, next: rename}

	for _, title := range []string{"Platform Engineer", "Data Engineer"} {
		indexed, _, err := searchdrain.Drain(ctx,
			searchdrain.Runner{Store: newDBStore(pool), Indexer: indexer},
			searchdrain.DeletionRunner{Store: newDeletionStore(pool), Deleter: facetDeleter{client: client, q: q}},
			searchdrain.RunOptions{BatchSize: 10, LeaseSeconds: 180, MaxAttempts: 3})
		if err != nil || indexed.Indexed != 1 {
			t.Fatalf("Drain: indexed %+v, err %v; want the one posting", indexed, err)
		}
		result, err := client.Search(ctx, search.SearchParams{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Hits) != 1 || result.Hits[0].Title != title {
			t.Fatalf("search shows %+v, want the posting as %q", result.Hits, title)
		}
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM search_outbox").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d entries left once the change is indexed, want none", left)
	}
}
