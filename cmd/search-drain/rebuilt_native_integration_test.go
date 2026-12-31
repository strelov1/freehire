//go:build integration

package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdbtest"
)

// The first load and a later rebuild over the working index both reach search
// through a drain run, on the real service.
func TestSearchDBRebuildPublishedByDrain(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	endpoint, stop := searchdbtest.Start(t, state, "--guard-drain")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "")
	ctx, pool := t.Context(), testdb.Pool(t)
	q := db.New(pool)
	client := search.NewClient(endpoint, searchdbtest.Key)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// scan is what reindex does before it saves the position: everything open goes
	// into a new index, and meanwhile the service keeps running.
	scan := func() (rb *search.Rebuild, save func()) {
		t.Helper()
		var source string
		var high int64
		ok(pool.QueryRow(ctx, "SELECT source, high_water FROM searchdb_origin").Scan(&source, &high))
		rb = client.NewFacetRebuild()
		ok(rb.Prepare(ctx))
		rows, err := pool.Query(ctx, "SELECT id FROM jobs WHERE closed_at IS NULL")
		ok(err)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		ok(err)
		jobs, err := q.GetJobsByIDs(ctx, ids)
		ok(err)
		docs, _, err := docBuilder{q}.build(ctx, jobs)
		ok(err)
		ok(rb.Push(ctx, docs))
		return rb, func() {
			t.Helper()
			ok(rb.Wait(ctx))
			from, err := search.ReadJobsPosition(ctx, endpoint, searchdbtest.Key, search.RebuiltJobs)
			ok(err)
			_, err = search.SaveJobsPosition(ctx, endpoint, searchdbtest.Key, search.RebuiltJobs,
				search.JobsCheckpoint{From: from, Source: source, Seq: high})
			ok(err)
		}
	}
	// expect checks what search answers with.
	expect := func(titles ...string) {
		t.Helper()
		result, err := client.Search(ctx, search.SearchParams{Limit: 20})
		ok(err)
		var got []string
		for _, hit := range result.Hits {
			got = append(got, hit.Title)
		}
		slices.Sort(got)
		if !slices.Equal(got, titles) {
			t.Fatalf("search returns %v, want %v", got, titles)
		}
	}
	drain := func() string {
		t.Helper()
		logs := captureLog(t)
		if code := drainCommand(t, pool, endpoint, searchdbtest.Key); code != 0 {
			t.Fatalf("exit %d\n%s", code, logs)
		}
		return logs.String()
	}
	published := func(logs, want string) {
		t.Helper()
		if !regexp.MustCompile(want).MatchString(logs) {
			t.Fatalf("log:\n%s", logs)
		}
		if _, err := search.ReadJobsPosition(ctx, endpoint, searchdbtest.Key, search.RebuiltJobs); !errors.Is(err, search.ErrNoIndex) {
			t.Fatalf("the rebuilt index is still there: %v", err)
		}
	}

	renamed := liveJob(t, pool, "renamed")
	closed := seedJob(t, pool, "closed", "Closed Engineer", "acme", "fp-closed", []string{}, nil)
	gone := seedJob(t, pool, "gone", "Gone Engineer", "acme", "fp-gone", []string{}, nil)
	pulled := seedJob(t, pool, "pulled", "Pulled Engineer", "acme", "fp-pulled", []string{}, nil)
	_, save := scan()
	save()
	published(drain(), "rebuild published: position=0 replay_ids=0 ")
	expect("Closed Engineer", "Engineer", "Gone Engineer", "Pulled Engineer")

	// A rebuild over the working index, with the drain busy while it loads.
	_, save = scan()
	testdb.Exec(t, pool, "UPDATE jobs SET title='Data Engineer', updated_at=clock_timestamp() WHERE id=$1", renamed)
	enqueue(t, pool, renamed)
	_, err := q.CloseJobByID(ctx, closed)
	ok(err)
	_, err = q.CloseJobByID(ctx, gone)
	ok(err)
	testdb.Exec(t, pool, "DELETE FROM jobs WHERE id=$1", gone)
	enqueue(t, pool, seedJob(t, pool, "new", "New Engineer", "acme", "fp-new", []string{}, nil))
	expect("Closed Engineer", "Engineer", "Gone Engineer", "Pulled Engineer")
	if logs := drain(); strings.Contains(logs, "rebuild") {
		t.Fatalf("touched an index still loading:\n%s", logs)
	}
	if u, d := queueSizes(t, pool); u+d != 0 {
		t.Fatalf("queues %d/%d", u, d)
	}
	expect("Data Engineer", "New Engineer", "Pulled Engineer")
	save()
	// Made private and taken out of the live index by a run that ended before it
	// could acknowledge that. Only the queue knows, and its lease still holds.
	testdb.Exec(t, pool, "UPDATE jobs SET is_private=true WHERE id=$1", pulled)
	testdb.Exec(t, pool, `INSERT INTO search_delete_outbox(job_id, claimed_at) VALUES ($1, now())
		ON CONFLICT (job_id) DO UPDATE SET claimed_at=now()`, pulled)
	removed, err := facetDeleter{client: client, q: q}.DeleteBatch(ctx, []int64{pulled})
	ok(err)
	ok(removed(ctx))
	expect("Data Engineer", "New Engineer")
	published(drain(), "rebuild published: position=[0-9]+ replay_ids=5 rejected_ids=0")
	expect("Data Engineer", "New Engineer")

	stop()
	endpoint, _ = searchdbtest.Start(t, state, "--guard-drain")
	client = search.NewClient(endpoint, searchdbtest.Key)
	drain()
	expect("Data Engineer", "New Engineer")
}
