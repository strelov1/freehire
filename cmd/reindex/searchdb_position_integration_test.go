//go:build integration

package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/platform/worker"
	"github.com/strelov1/freehire/internal/search/search"
)

// A SearchDB rebuild swaps nothing: it leaves the new index with the history
// position read before the scan, and the drain replays into it whatever is
// acknowledged while it loads. It records that on the index it made and on no
// other. Meilisearch is swapped here, as before.
func TestSearchDBRebuildLeavesPublishingToTheDrain(t *testing.T) {
	const rebuiltPosition, livePosition = "/indexes/jobs_rebuild/drain-position", "/indexes/jobs/drain-position"
	const lost, lostAndPublished = 0, 1 // the position is in, but no reply comes
	fresh := search.JobsPosition{Instance: "candidate", Guarded: true}
	for _, tc := range []struct {
		name     string
		searchDB bool
		batch    string // the outcome of the pushed documents
		put      int    // the reply to the position
		code     int
		// after is what the engine is asked once the documents and the position are in.
		after []string
	}{
		{"saved", true, "succeeded", http.StatusOK, 0, nil},
		{"saved without a reply", true, "succeeded", lost, 0, nil},
		{"published without a reply", true, "succeeded", lostAndPublished, 0, nil},
		{"refused", true, "succeeded", http.StatusServiceUnavailable, 1, []string{"DELETE /indexes/jobs_rebuild"}},
		{"failed batch", true, "failed", http.StatusOK, 1, []string{"DELETE /indexes/jobs_rebuild"}},
		{"meilisearch", false, "succeeded", 0, 0, []string{"POST /swap-indexes", "DELETE /indexes/jobs_rebuild"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := testdb.Pool(t)
			testdb.Exec(t, pool, `INSERT INTO jobs (source, external_id, url, title, description, company_slug, public_slug, category)
				VALUES ('test', '1', 'http://example.test', 'Engineer', 'Build things.', 'acme', 'engineer', 'backend')`)
			testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin', high_water=5")
			testdb.Exec(t, pool, "INSERT INTO search_outbox(job_id, job_posted_at, created_at) SELECT id, created_at, now()-interval '1 hour' FROM jobs")
			redis := miniredis.RunT(t)

			var saves []search.JobsCheckpoint
			held := fresh
			var requests []string // every change asked of the engine
			pushed, paused, mark := false, false, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					requests = append(requests, r.Method+" "+r.URL.Path)
				}
				switch {
				case r.Method == http.MethodGet && (r.URL.Path == livePosition || r.URL.Path == rebuiltPosition):
					if published := tc.put == lostAndPublished && held != fresh; published != (r.URL.Path == livePosition) {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					now := held
					if pushed && now == fresh {
						now.Instance = "another"
					}
					if err := json.NewEncoder(w).Encode(now); err != nil {
						t.Error(err)
					}
				case r.URL.Path == rebuiltPosition:
					var c search.JobsCheckpoint
					if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
						t.Error(err)
					}
					saves, mark = append(saves, c), len(requests)
					if tc.put == http.StatusServiceUnavailable {
						w.WriteHeader(tc.put)
						return
					}
					held = search.JobsPosition{Instance: fresh.Instance, Source: c.Source, Seq: c.Seq, Guarded: true}
					if tc.put != http.StatusOK {
						panic(http.ErrAbortHandler)
					}
					if err := json.NewEncoder(w).Encode(held); err != nil {
						t.Error(err)
					}
				case r.URL.Path == "/tasks/2":
					_, _ = fmt.Fprintf(w, `{"uid":2,"status":%q}`, tc.batch)
				case strings.HasPrefix(r.URL.Path, "/tasks/"):
					_, _ = io.WriteString(w, `{"uid":1,"status":"succeeded"}`)
				default:
					// The log goes on from before the first page is read.
					testdb.Exec(t, pool, "UPDATE searchdb_origin SET high_water=high_water+1")
					task := 1
					if r.URL.Path == "/indexes/jobs_rebuild/documents" {
						pushed, paused, mark = true, redis.Exists(worker.PauseKey(worker.SearchDrainJob)), len(requests)
						task = 2
					}
					w.WriteHeader(http.StatusAccepted)
					_, _ = fmt.Fprintf(w, `{"taskUid":%d,"status":"enqueued"}`, task)
				}
			}))
			defer server.Close()

			searchDB := ""
			if tc.searchDB {
				searchDB = "1"
			}
			for key, value := range map[string]string{
				"DATABASE_URL": pool.Config().ConnString(), "ANALYTICS_DATABASE_URL": "",
				"MEILI_URL": server.URL, "MEILI_MASTER_KEY": "test", "REDIS_URL": "redis://" + redis.Addr(),
				"FREEHIRE_SEARCHDB": searchDB, "FREEHIRE_SEARCHDB_ROLLBACK": "", "FREEHIRE_NATIVE_ADDR": "",
				"FACETD_URL": "", "REINDEX_DEDUP": "", "REINDEX_DEDUP_ONLY": "", "REINDEX_MIN_FREE_GB": "0",
			} {
				t.Setenv(key, value)
			}
			var logs bytes.Buffer
			log.SetOutput(&logs)
			previousFlags, previousArgs := flag.CommandLine, os.Args
			flag.CommandLine = flag.NewFlagSet("reindex", flag.ContinueOnError)
			os.Args = []string{"reindex"}
			defer func() {
				flag.CommandLine, os.Args = previousFlags, previousArgs
				log.SetOutput(os.Stderr)
			}()

			code := run()
			if code != tc.code || !pushed || !slices.Equal(requests[mark:], tc.after) {
				t.Fatalf("exit %d pushed %t then %v\n%s", code, pushed, requests[mark:], logs.String())
			}
			var want []search.JobsCheckpoint
			if tc.searchDB && tc.batch == "succeeded" {
				want = []search.JobsCheckpoint{{From: fresh, Source: "origin", Seq: 5}}
			}
			if !slices.Equal(saves, want) {
				t.Fatalf("saved %+v", saves)
			}
			if paused == tc.searchDB {
				t.Fatalf("drain paused during the load: %t", paused)
			}
			// Only Meilisearch is owed nothing for what was queued before the load.
			if queued := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox"); (queued == 1) != tc.searchDB {
				t.Fatalf("queued %d", queued)
			}
			if promised := strings.Contains(logs.String(), "next search-drain run"); promised != (tc.searchDB && tc.code == 0) {
				t.Fatalf("log:\n%s", logs.String())
			}
		})
	}
}
