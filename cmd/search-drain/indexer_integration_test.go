//go:build integration

package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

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
