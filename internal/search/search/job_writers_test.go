package search

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestJobWriters(t *testing.T) {
	ctx := t.Context()
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "0")
	t.Setenv("FREEHIRE_SEARCHDB", "0")
	classic, err := NewJobWriters(ctx, "http://localhost:7700", "key")
	if err != nil || classic.Rollback != nil || classic.Primary.confirmWrites {
		t.Fatal("expected regular writer")
	}
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	if _, err := NewJobWriters(ctx, "http://localhost:7700", "key"); err == nil {
		t.Fatal("mirror without SearchDB")
	}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "127.0.0.1:0")
	var writes, polls, facets atomic.Int32
	engine := func(key string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+key {
				t.Error("wrong credential")
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/version":
				_, _ = fmt.Fprint(w, `{"pkgVersion":"1.57.0"}`)
			case "/indexes/jobs":
				_, _ = fmt.Fprint(w, `{"uid":"jobs","primaryKey":"id"}`)
			case "/indexes/jobs/stats":
				_, _ = fmt.Fprint(w, `{"numberOfDocuments":1}`)
			case "/experimental-features":
				_, _ = fmt.Fprint(w, `{"editDocumentsByFunction":true}`)
			case "/indexes/jobs/search":
				_, _ = fmt.Fprint(w, `{"estimatedTotalHits":1,"hits":[]}`)
			case "/indexes/jobs/documents", "/indexes/jobs/documents/edit", "/indexes/jobs/documents/delete-batch":
				writes.Add(1)
				w.WriteHeader(http.StatusAccepted)
				_, _ = fmt.Fprint(w, `{"taskUid":5,"indexUid":"jobs","status":"succeeded"}`)
			case "/tasks/5":
				polls.Add(1)
				_, _ = fmt.Fprint(w, `{"uid":5,"indexUid":"jobs","status":"succeeded"}`)
			default:
				t.Errorf("unexpected endpoint %s", r.URL.Path)
			}
		}))
	}
	live, backup := engine("live"), engine("backup")
	defer live.Close()
	defer backup.Close()
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected credentials")
		}
		switch r.URL.Path {
		case "/ready":
			_, _ = fmt.Fprint(w, `{"ready":true}`)
		case "/write":
			facets.Add(1)
			_, _ = fmt.Fprint(w, `{"generation":5}`)
		default:
			t.Errorf("unexpected facetd request %s", r.URL.Path)
		}
	}))
	defer old.Close()
	t.Setenv("MEILI_ROLLBACK_URL", backup.URL)
	t.Setenv("FACETD_ROLLBACK_URL", old.URL)
	w, err := NewJobWriters(ctx, live.URL, "live")
	if err != nil {
		t.Fatal(err)
	}
	for _, client := range []*Client{w.Primary, w.Rollback} {
		if client.native != nil || !client.confirmWrites {
			t.Fatal("expected confirmed HTTP writer")
		}
		if err := client.DeleteJobs(ctx, []int64{15}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.SetViewCounts(ctx, map[int64]int64{12: 34}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ExpireFresh(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := w.Facets.Write(ctx, FacetdWrite{Delete: []int64{15}}); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 6 || polls.Load() != 6 || facets.Load() != 1 {
		t.Fatalf("writes=%d, polls=%d, facetd=%d", writes.Load(), polls.Load(), facets.Load())
	}
}

// Every worker builds its URLs from the origin, which an operator may end in a slash.
func TestClientTakesAnOriginWithATrailingSlash(t *testing.T) {
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "//") {
			t.Errorf("asked for %s", r.URL.Path)
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
		}
		_, _ = fmt.Fprint(w, `{"taskUid":5,"uid":5,"indexUid":"jobs","status":"succeeded"}`)
	}))
	defer engine.Close()
	for _, client := range []*Client{NewClient(engine.URL+"/", "test"), newConfirmedWriter(engine.URL+"/", "test")} {
		if err := client.CloseJobs(t.Context(), []int64{15}); err != nil {
			t.Error(err)
		}
	}
}

func TestConfirmedTaskKeepsContextError(t *testing.T) {
	c := newConfirmedWriter("http://localhost:17802", "test")
	expired, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, ctx := range []context.Context{expired, canceled} {
		if err := c.awaitTask(ctx, c.facet, 7); !errors.Is(err, ctx.Err()) {
			t.Errorf("expected %v, got %v", ctx.Err(), err)
		}
	}
}
