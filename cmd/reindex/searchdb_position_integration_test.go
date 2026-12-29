//go:build integration

package main

import (
	"bytes"
	"flag"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
)

// A full load must hand the drain the history position it read before the scan:
// whatever is acknowledged while it loads is replayed into the new index.
func TestSearchDBLoadSavesItsPosition(t *testing.T) {
	fresh := search.JobsPosition{Instance: "swapped", Guarded: true}
	for _, tc := range []struct {
		name string
		put  int
		code int
	}{
		{"saved", http.StatusOK, 0},
		{"refused", http.StatusServiceUnavailable, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := testdb.Pool(t)
			testdb.Exec(t, pool, `INSERT INTO jobs (source, external_id, url, title, description, company_slug, public_slug, category)
				VALUES ('test', '1', 'http://example.test', 'Engineer', 'Build things.', 'acme', 'engineer', 'backend')`)
			testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin', high_water=5")

			var saves []search.JobsCheckpoint
			pushed := false
			held := search.JobsPosition{Instance: "before the swap"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/indexes/jobs/drain-position" && r.Method == http.MethodGet:
					if err := json.NewEncoder(w).Encode(held); err != nil {
						t.Error(err)
					}
				case r.URL.Path == "/indexes/jobs/drain-position":
					var c search.JobsCheckpoint
					if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
						t.Error(err)
					}
					saves = append(saves, c)
					if tc.put != http.StatusOK {
						w.WriteHeader(tc.put)
						return
					}
					if err := json.NewEncoder(w).Encode(search.JobsPosition{Instance: fresh.Instance, Source: c.Source, Seq: c.Seq, Guarded: true}); err != nil {
						t.Error(err)
					}
				case strings.HasPrefix(r.URL.Path, "/tasks/"):
					_, _ = io.WriteString(w, `{"uid":1,"status":"succeeded"}`)
				default:
					if strings.HasSuffix(r.URL.Path, "/documents") {
						pushed = true
						testdb.Exec(t, pool, "UPDATE searchdb_origin SET high_water=9")
					}
					if r.URL.Path == "/swap-indexes" {
						held = fresh
					}
					w.WriteHeader(http.StatusAccepted)
					_, _ = io.WriteString(w, `{"taskUid":1,"status":"enqueued"}`)
				}
			}))
			defer server.Close()

			for key, value := range map[string]string{
				"DATABASE_URL": pool.Config().ConnString(), "ANALYTICS_DATABASE_URL": "",
				"MEILI_URL": server.URL, "MEILI_MASTER_KEY": "test", "REDIS_URL": "redis://127.0.0.1:1",
				"FREEHIRE_SEARCHDB": "1", "FREEHIRE_SEARCHDB_ROLLBACK": "", "FREEHIRE_NATIVE_ADDR": "",
				"REINDEX_DEDUP": "", "REINDEX_DEDUP_ONLY": "", "REINDEX_MIN_FREE_GB": "0",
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
			want := search.JobsCheckpoint{From: fresh, Source: "origin", Seq: 5}
			if code != tc.code || !pushed || len(saves) != 1 || saves[0] != want {
				t.Fatalf("exit %d pushed %t saves %+v\n%s", code, pushed, saves, logs.String())
			}
			if command := "search-drain -loaded-at=5"; strings.Contains(logs.String(), command) != (tc.code != 0) {
				t.Fatalf("command in the log:\n%s", logs.String())
			}
		})
	}
}
