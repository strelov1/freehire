//go:build integration

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// The engine gets a wave's marks before its documents (see IndexBatch), and refusing one does not hold
// back the other. Refused documents have to fail the wave with an error the runner splits it on, refused
// marks or not: under ErrSkipWave a wave over the engine's payload limit would come back unchanged with
// every lease.
func TestIntegration_EngineRefusesTheMarksOrTheDocumentsOfAWave(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Pool(t)
	q := db.New(pool)
	shownID := seedJob(t, pool, "shown", "Backend Engineer", "acme", "fp-a", []string{"Berlin"}, nil)
	withheldID := seedJob(t, pool, "withheld", "Backend Engineer", "acme", "fp-b", []string{"Paris"}, nil)
	if _, err := pool.Exec(ctx, "UPDATE jobs SET description = '' WHERE id = $1", withheldID); err != nil {
		t.Fatal(err)
	}
	jobs, err := q.GetJobsByIDs(ctx, []int64{shownID, withheldID})
	if err != nil {
		t.Fatal(err)
	}

	const marks, documents = "/indexes/jobs/documents/edit", "/indexes/jobs/documents"
	for _, refused := range [][]string{{marks}, {documents}, {marks, documents}} {
		t.Run(strings.Join(refused, " and "), func(t *testing.T) {
			var sent []string
			engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent = append(sent, r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				if slices.Contains(refused, r.URL.Path) {
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					_, _ = io.WriteString(w, `{"message":"too large","code":"payload_too_large","type":"invalid_request","link":""}`)
					return
				}
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, `{"taskUid":1}`)
			}))
			defer engine.Close()

			_, err := searchIndexer{client: search.NewClient(engine.URL, "test-key"), q: q}.IndexBatch(ctx, jobs)
			if err == nil || errors.Is(err, searchdrain.ErrSkipWave) == slices.Contains(refused, documents) {
				t.Errorf("IndexBatch returned %v; want an error, ErrSkipWave only if the documents were taken", err)
			}
			if want := []string{marks, documents}; !slices.Equal(sent, want) {
				t.Errorf("the engine was sent %v, want %v", sent, want)
			}
		})
	}
}

// damageForms makes reading this job's captured form fail with sqlstate, as a damaged row does.
func damageForms(t *testing.T, pool *pgxpool.Pool, sqlstate string, id int64) {
	t.Helper()
	testdb.Exec(t, pool, "INSERT INTO apply_forms (job_id, provider, payload) SELECT id, 'greenhouse', '{}' FROM jobs")
	testdb.Exec(t, pool, fmt.Sprintf(`CREATE FUNCTION form_readable(id bigint) RETURNS boolean LANGUAGE plpgsql AS $$
		BEGIN IF id = %d THEN RAISE EXCEPTION 'damaged' USING ERRCODE = '%s'; END IF; RETURN true; END $$`, id, sqlstate))
	testdb.Exec(t, pool, "ALTER TABLE apply_forms RENAME TO apply_forms_stored")
	testdb.Exec(t, pool, "CREATE VIEW apply_forms AS SELECT * FROM apply_forms_stored WHERE form_readable(job_id)")
}

// A damaged form never becomes readable. Skipping its wave would keep every other job of the wave
// out of search for as long as the damaged one is queued with them.
func TestIntegration_UnreadableFormOfOneJob(t *testing.T) {
	for _, tc := range []struct {
		name, sqlstate      string
		indexed, dead, left int
	}{
		{"damaged", "XX001", 2, 1, 1},
		{"statement timeout", "57014", 0, 0, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := testdb.Pool(t)
			ids := make([]int64, 3)
			for i := range ids {
				ids[i] = seedJob(t, pool, fmt.Sprint("job-", i), "Engineer", "acme", fmt.Sprint("fp-", i), []string{}, nil)
				enqueue(t, pool, ids[i])
			}
			damageForms(t, pool, tc.sqlstate, ids[1])
			engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					w.WriteHeader(http.StatusAccepted)
				}
				_, _ = io.WriteString(w, `{"taskUid":1,"uid":1,"status":"succeeded"}`)
			}))
			defer engine.Close()

			runner := searchdrain.Runner{
				Store:   newDBStore(pool),
				Indexer: searchIndexer{client: search.NewClient(engine.URL, "test-key"), q: db.New(pool)},
			}
			stats, err := runner.Run(t.Context(), searchdrain.RunOptions{BatchSize: 10, LeaseSeconds: 60, MaxAttempts: 3, CallTimeout: 10 * time.Second})
			if err != nil || stats.Indexed != tc.indexed || stats.DeadLettered != tc.dead || stats.Failed != 0 {
				t.Fatalf("stats %+v: %v", stats, err)
			}
			if left := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox"); left != tc.left {
				t.Errorf("%d entries left, want %d", left, tc.left)
			}
			if dead := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE job_id=$1 AND failed_at IS NOT NULL", ids[1]); dead != tc.dead {
				t.Errorf("the damaged job is dead-lettered %d times, want %d", dead, tc.dead)
			}
		})
	}
}
