//go:build integration

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdbtest"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

func TestSearchDBRecovery(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "state")
	older := filepath.Join(root, "older")
	endpoint, stop := searchdbtest.Start(t, dir, "--guard-drain")
	ctx := t.Context()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool := testdb.Pool(t)
	q := db.New(pool)
	var client *search.Client
	var runner searchdrain.Runner
	var remove searchdrain.DeletionRunner
	store := newDBStore(pool)
	dstore := newDeletionStore(pool)
	opt := searchdrain.RunOptions{BatchSize: 20, LeaseSeconds: 180, MaxAttempts: 3}
	connect := func() {
		client = search.NewClient(endpoint, searchdbtest.Key)
		runner = searchdrain.Runner{Store: store, Indexer: searchIndexer{client: client, q: q}}
		remove = searchdrain.DeletionRunner{Store: dstore, Deleter: facetDeleter{client: client, q: q}}
	}
	start := func(state string) {
		endpoint, stop = searchdbtest.Start(t, state, "--guard-drain")
		connect()
	}
	// Only the first run names a position: the test loads the empty index itself.
	loadedAt := int64(0)
	recover := func() (*drainRecovery, error) {
		return beginRecovery(ctx, pool, endpoint, searchdbtest.Key, client, loadedAt, opt)
	}
	begin := func() *drainRecovery {
		t.Helper()
		r, err := recover()
		ok(err)
		loadedAt = -1
		store.recovery, dstore.recovery = r, r
		return r
	}
	drain := func() (int, int) {
		t.Helper()
		r := begin()
		defer r.close()
		a, b, err := searchdrain.Drain(ctx, runner, remove, opt)
		ok(err)
		if a.Failed+b.Failed+a.DeadLettered+b.DeadLettered != 0 {
			t.Fatalf("failed batches %+v %+v", a, b)
		}
		ok(r.finish(ctx))
		return a.Indexed, b.Deleted
	}
	expect := func(titles ...string) {
		t.Helper()
		x, err := client.Search(ctx, search.SearchParams{Limit: 20})
		ok(err)
		got := map[string]bool{}
		for _, h := range x.Hits {
			got[h.Title] = true
		}
		if len(x.Hits) != len(titles) {
			t.Fatalf("got %d hits, expected %d", len(x.Hits), len(titles))
		}
		for _, title := range titles {
			if !got[title] {
				t.Fatalf("missing %q", title)
			}
		}
	}
	size := func(ups, dels int) {
		t.Helper()
		var u, d int
		ok(pool.QueryRow(ctx, "select (select count(*) from search_outbox), (select count(*) from search_delete_outbox)").Scan(&u, &d))
		if u != ups || d != dels {
			t.Fatalf("queues %d/%d, want %d/%d", u, d, ups, dels)
		}
	}
	add := func(slug, title string) int64 {
		id := seedJob(t, pool, slug, title, "acme", "fp-"+slug, []string{"Lisbon"}, nil)
		enqueue(t, pool, id)
		return id
	}
	connect()
	ok(client.EnsureIndex(ctx))
	renamed := add("first", "First Engineer")
	gone := add("gone", "Gone Engineer")
	if u, d := drain(); u != 2 || d != 0 {
		t.Fatalf("initial %d/%d", u, d)
	}
	expect("First Engineer", "Gone Engineer")
	size(0, 0)
	stop()
	ok(os.CopyFS(older, os.DirFS(dir)))
	start(dir)
	// A new title, a physical removal and seven new arrivals on the writer.
	_, err := pool.Exec(ctx, "update jobs set title='Data Engineer',updated_at=clock_timestamp() where id=$1", renamed)
	ok(err)
	enqueue(t, pool, renamed)
	_, err = q.CloseJobByID(ctx, gone)
	ok(err)
	_, err = pool.Exec(ctx, "delete from jobs where id=$1", gone)
	ok(err)
	want := []string{"Data Engineer"}
	for i := 0; i < 7; i++ {
		title := fmt.Sprintf("Engineer %d", i)
		add(fmt.Sprintf("new-%d", i), title)
		want = append(want, title)
	}
	opt.MaxPerRun = 3
	if u, d := drain(); u != 3 || d != 1 {
		t.Fatalf("limited %d/%d", u, d)
	}
	size(5, 0)
	position, err := search.ReadJobsPosition(ctx, endpoint, searchdbtest.Key, search.LiveJobs)
	ok(err)
	if position.Guarded {
		t.Fatal("queued work kept reads closed")
	}
	stop()
	start(dir)
	opt.MaxPerRun = 0
	if u, d := drain(); u != 5 || d != 0 {
		t.Fatalf("resume %d/%d", u, d)
	}
	size(0, 0)
	expect(want...)
	if u, d := drain(); u+d != 0 {
		t.Fatalf("idle %d/%d", u, d)
	}
	// A rollback to an older copy. The writer has already acknowledged all
	// nine changed IDs against a newer generation.
	stop()
	start(older)
	assertFenced := func() {
		t.Helper()
		var response struct{ Status string }
		if err := search.SearchDBRequest(ctx, endpoint, searchdbtest.Key, "GET", "/health", nil, &response); err == nil || !strings.HasSuffix(err.Error(), " returned 503") {
			t.Fatalf("health of a restored node before recovery: %v", err)
		}
		if err := search.SearchDBRequest(ctx, endpoint, searchdbtest.Key, "POST", "/indexes/jobs/search", map[string]int{"limit": 10}, &response); err == nil || !strings.HasSuffix(err.Error(), " returned 503") {
			t.Fatalf("search of a restored node before recovery: %v", err)
		}
		for _, query := range []string{"", "Data OR Gone"} {
			if _, err := client.Search(ctx, search.SearchParams{Query: query, Limit: 1}); !errors.Is(err, search.ErrBusy) {
				t.Fatalf("expected guarded native search %q, got %v", query, err)
			}
		}
		reqs := []search.FacetReq{{Attr: "countries"}}
		if _, err := client.DisjunctiveFacetCounts(ctx, "", reqs, nil); !errors.Is(err, search.ErrBusy) {
			t.Fatalf("expected guarded native facets, got %v", err)
		}
	}
	assertFenced()
	size(0, 0)
	_, err = pool.Exec(ctx, "insert into search_delete_outbox(job_id,attempts,failed_at) values($1,3,now())", gone)
	ok(err)
	// One run replays them from the log, past a dead letter that stays queued.
	if u, d := drain(); u+d != 0 {
		t.Fatalf("catchup used the queues %d/%d", u, d)
	}
	expect(want...)
	size(0, 1)
	_, err = pool.Exec(ctx, "delete from search_delete_outbox")
	ok(err)
	if u, d := drain(); u+d != 0 {
		t.Fatalf("after catchup %d/%d", u, d)
	}
	// A crashed worker after the Postgres commit cannot advance the cursor
	// on a replacement process. A second writer cannot acquire its lock.
	r := begin()
	defer r.close()
	if other, err := recover(); err == nil {
		other.close()
		t.Fatal("second writer acquired lock")
	}
	enqueue(t, pool, renamed)
	a, err := runner.Run(ctx, opt)
	ok(err)
	if a.Indexed != 1 {
		t.Fatalf("write before lost receipt %+v", a)
	}
	stop()
	start(older)
	if r.finish(ctx) == nil {
		t.Fatal("stale receipt accepted")
	}
	r.close()
	if u, d := drain(); u+d != 0 {
		t.Fatalf("replay after checkpoint loss %d/%d", u, d)
	}
	expect(want...)
	size(0, 0)
	// A source edit missed by the normal outbox must be found by the cyclic audit.
	_, err = pool.Exec(ctx, "update jobs set title='Platform Engineer',updated_at=updated_at+interval '1 minute' where id=$1", renamed)
	ok(err)
	size(0, 0)
	if u, _ := drain(); u == 0 {
		drain()
	}
	want[0] = "Platform Engineer"
	expect(want...)
	size(0, 0)
	// This orphan was never in either Postgres table. Only the reverse walk
	// can discover it. The normal removal worker must handle its ID.
	orphan := search.JobDocument{ID: 9999988}
	orphan.Title = "Orphan"
	ok(client.IndexJobs(ctx, []search.JobDocument{orphan}))
	if u, d := drain(); u != 0 || d != 1 {
		t.Fatalf("orphan repair %d/%d", u, d)
	}
	expect(want...)
	// A dead ledger write must roll back the deletion of the claimed outbox row.
	r = begin()
	defer r.close()
	enqueue(t, pool, renamed)
	claimed, err := store.Claim(ctx, 20, 180)
	ok(err)
	if len(claimed) != 1 {
		t.Fatal("missing claim")
	}
	rows, err := store.Jobs(ctx, []int64{renamed})
	ok(err)
	claimed[0].JobUpdatedAt = rows[0].UpdatedAt.Time
	_, err = pool.Exec(ctx, "alter table searchdb_acked add constraint reject_new check(false) not valid")
	ok(err)
	if store.Complete(ctx, claimed) == nil {
		t.Fatal("history error was ignored")
	}
	size(1, 0)
	if r.finish(ctx) == nil {
		t.Fatal("checkpoint advanced past a failed acknowledgement")
	}
}
