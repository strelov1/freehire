//go:build integration

package main

import (
	"net/http"
	"os"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdbtest"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// Run the same handoff with a real Meilisearch in public CI and with the
// native service wherever FREEHIRE_NATIVE_BIN is available.
func TestMeiliFallback(t *testing.T) {
	if os.Getenv("FREEHIRE_NATIVE_BIN") != "" {
		t.Run("native", func(t *testing.T) { testMeiliFallback(t, true) })
		return
	}
	t.Run("simulated", func(t *testing.T) { testMeiliFallback(t, false) })
}

func testMeiliFallback(t *testing.T, native bool) {
	t.Helper()
	ctx, pool := t.Context(), testdb.Pool(t)
	for _, name := range []string{"FREEHIRE_SEARCHDB", "FREEHIRE_NATIVE_ADDR", "FREEHIRE_SEARCHDB_RELEASE",
		"FREEHIRE_SEARCHDB_ROLLBACK", "FACETD_URL", "FACETD_ROLLBACK_URL"} {
		t.Setenv(name, "")
	}
	meili, key := startMeiliImage(t, "getmeili/meilisearch:v1.57.0")
	reader := search.NewClient(meili, key)
	if err := reader.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	check := func(c *search.Client, id int64, title string) {
		t.Helper()
		got, err := c.Search(ctx, search.SearchParams{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Hits) != 1 || got.Hits[0].ID != id || got.Hits[0].Title != title {
			t.Fatalf("expected only job %d %q, got %v", id, title, got.Hits)
		}
	}
	// The mirror requires a populated fallback index before it takes claims.
	old := liveJob(t, pool, "old")
	enqueue(t, pool, old)
	if code := drainCommand(t, pool, meili, key); code != 0 {
		t.Fatalf("seed Meilisearch: exit %d", code)
	}
	check(reader, old, "Engineer")

	primary, primaryKey, stop := fallbackPrimary(t, native)
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("MEILI_ROLLBACK_URL", meili)
	t.Setenv("MEILI_ROLLBACK_KEY", key)
	testdb.Exec(t, pool, "UPDATE jobs SET title='Mirrored Engineer' WHERE id=$1", old)
	enqueue(t, pool, old)
	if code := drainCommand(t, pool, primary, primaryKey, "-loaded-at=0"); code != 0 {
		t.Fatalf("start mirror: exit %d", code)
	}
	if u, d := queueSizes(t, pool); u+d != 0 {
		t.Fatalf("healthy mirror left %d/%d queued", u, d)
	}
	check(reader, old, "Mirrored Engineer")
	if native {
		check(search.NewClient(primary, primaryKey), old, "Mirrored Engineer")
	}

	// Lose SearchDB after preflight. Meilisearch still receives both changes,
	// but neither claim may be acknowledged on its receipt alone.
	client, mirror, err := drainClients(ctx, primary, primaryKey)
	if err != nil || mirror == nil {
		t.Fatalf("open mirror: %v", err)
	}
	stop()
	q := db.New(pool)
	if _, err := q.CloseJobByID(ctx, old); err != nil {
		t.Fatal(err)
	}
	id := seedJob(t, pool, "new", "New Engineer", "acme", "fp-new", []string{}, nil)
	enqueue(t, pool, id)
	_, _, err = searchdrain.Drain(ctx,
		searchdrain.Runner{Store: newDBStore(pool), Indexer: searchIndexer{client: client, q: q, rollback: mirror}},
		searchdrain.DeletionRunner{Store: newDeletionStore(pool), Deleter: facetDeleter{client: client, q: q, rollback: mirror}},
		replayOptions())
	if err != nil || !mirror.failed {
		t.Fatalf("lost SearchDB: mirror failed=%t, error=%v", mirror.failed, err)
	}
	for table, job := range map[string]int64{"search_outbox": id, "search_delete_outbox": old} {
		if testdb.Count(t, pool, "SELECT count(*) FROM "+table+" WHERE job_id=$1 AND claimed_at IS NOT NULL AND attempts=0", job) != 1 {
			t.Fatalf("%s lost the unconfirmed claim for %d", table, job)
		}
	}
	check(reader, id, "New Engineer")

	// After the sole writer has stopped, mirror-off releases its leases.
	// The Meilisearch-only retry must read the latest row and keep the old job hidden.
	testdb.Exec(t, pool, "UPDATE jobs SET title='Latest Engineer' WHERE id=$1", id)
	testdb.Exec(t, pool, "UPDATE search_outbox SET claimed_at=NULL")
	testdb.Exec(t, pool, "UPDATE search_delete_outbox SET claimed_at=NULL")
	t.Setenv("FREEHIRE_SEARCHDB", "")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "")
	if code := drainCommand(t, pool, meili, key); code != 0 {
		t.Fatalf("resume on Meilisearch: exit %d", code)
	}
	if u, d := queueSizes(t, pool); u+d != 0 {
		t.Fatalf("Meilisearch left %d/%d queued", u, d)
	}
	check(reader, id, "Latest Engineer")
}

func fallbackPrimary(t *testing.T, native bool) (endpoint, key string, stop func()) {
	t.Helper()
	if !native {
		engine := newFakeSearchDB(t, search.JobsPosition{Instance: "fresh", Guarded: true})
		return engine.url, "test", func() {
			engine.refuse = func(string, []int64) int { return http.StatusServiceUnavailable }
		}
	}
	endpoint, stop = searchdbtest.Start(t, t.TempDir(), "--guard-drain")
	if err := search.NewClient(endpoint, searchdbtest.Key).EnsureIndex(t.Context()); err != nil {
		t.Fatal(err)
	}
	return endpoint, searchdbtest.Key, stop
}
