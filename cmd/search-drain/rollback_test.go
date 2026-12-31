package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

func TestRollbackConfig(t *testing.T) {
	t.Setenv("FACETD_ROLLBACK_URL", "")
	ctx := t.Context()
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "")
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("MEILI_ROLLBACK_URL", "invalid")
	_, r, err := drainClients(ctx, "http://localhost:7802", "first")
	if err != nil || r != nil {
		t.Fatal("rollback should be disabled by default")
	}
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	for _, tc := range []struct{ primary, target, key string }{
		{"http://localhost", "http://127.0.0.1:80/", "second"},
		{"http://[::1]:7802", "http://127.0.0.1:7802", "second"},
		{"https://Search.example", "https://search.example.:443", "second"},
		{"http://localhost:7802", "http://user@localhost", "second"},
		{"http://localhost:7802", "http://example.com", "second"},
		{"http://localhost:7802", "http://localhost?key=second", "second"},
		{"http://localhost:7802", "http://localhost", "first"},
		{"http://localhost:7802", "http://localhost", ""},
		{"http://localhost:7802", "http://localhost", " second"},
	} {
		t.Setenv("MEILI_ROLLBACK_URL", tc.target)
		t.Setenv("MEILI_ROLLBACK_KEY", tc.key)
		_, _, err := drainClients(ctx, tc.primary, "first")
		if err == nil || strings.Contains(err.Error(), "second") || strings.Contains(err.Error(), "first") {
			t.Fatal("bad or unsafe config error")
		}
	}
	for _, mode := range []string{"bad key", "empty", "not meili", "markers disabled"} {
		var mirror pilotEngine
		t.Setenv("MEILI_ROLLBACK_URL", mirror.serve(t, "backup", mode))
		key := "backup"
		if mode == "bad key" {
			key = "unaccepted"
		}
		t.Setenv("MEILI_ROLLBACK_KEY", key)
		if _, _, err := drainClients(ctx, "http://localhost:7802", "first"); err == nil || strings.Contains(err.Error(), key) {
			t.Errorf("unsafe preflight for %s", mode)
		}
	}
	t.Setenv("FREEHIRE_SEARCHDB", "0")
	if _, _, err := drainClients(ctx, "http://localhost:7802", "first"); err == nil || !strings.Contains(err.Error(), "FREEHIRE_SEARCHDB=1") {
		t.Fatal(err)
	}
}

type pilotEngine struct {
	mu     sync.Mutex
	bodies []string
	polls  int
}

func (e *pilotEngine) serve(t *testing.T, key, mode string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "bad credential", http.StatusUnauthorized)
			return
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/experimental-features":
			_, _ = fmt.Fprintf(w, `{"editDocumentsByFunction":%t}`, mode != "markers disabled")
		case "/indexes/jobs/search":
			_, _ = fmt.Fprint(w, `{"estimatedTotalHits":1,"hits":[]}`)
		case "/version":
			if mode == "not meili" {
				http.NotFound(w, r)
				return
			}
			_, _ = fmt.Fprint(w, `{"pkgVersion":"1.57.0"}`)
		case "/indexes/jobs":
			_, _ = fmt.Fprint(w, `{"uid":"jobs","primaryKey":"id"}`)
		case "/indexes/jobs/stats":
			if mode == "empty" {
				_, _ = fmt.Fprint(w, `{"numberOfDocuments":0}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"numberOfDocuments":42}`)
		case "/indexes/jobs/documents", "/indexes/jobs/documents/edit", "/indexes/jobs/documents/delete-batch":
			body, _ := io.ReadAll(r.Body)
			e.bodies = append(e.bodies, string(body))
			if mode == "refused" {
				http.Error(w, "private response", http.StatusForbidden)
				return
			}
			if mode == "redirect" {
				http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			if mode == "missing" {
				_, _ = fmt.Fprint(w, `{"indexUid":"jobs","status":"succeeded"}`)
				return
			}
			if mode == "async" {
				_, _ = fmt.Fprintf(w, `{"indexUid":"jobs","taskUid":%d,"status":"enqueued"}`, len(e.bodies))
				return
			}
			// Even an immediate success must be verified during a pilot.
			_, _ = fmt.Fprintf(w, `{"indexUid":"jobs","taskUid":%d,"status":"succeeded"}`, len(e.bodies))
		default:
			if !strings.HasPrefix(r.URL.Path, "/tasks/") {
				t.Errorf("unexpected %s", r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			e.polls++
			uid, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/tasks/"))
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if mode == "mismatch" {
				uid = 99
			}
			status := "succeeded"
			if mode == "failed" || mode == "canceled" {
				status = mode
			}
			_, _ = fmt.Fprintf(w, `{"indexUid":"jobs","uid":%d,"status":%q,"error":{"message":"private response"}}`, uid, status)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// Inject the output of the document and deletion builders into the real drain.
type pilotWaves struct {
	ix  searchIndexer
	del facetDeleter
}

func (p pilotWaves) IndexBatch(ctx context.Context, _ []db.Job) (searchdrain.Wait, error) {
	return p.ix.writeJobs(ctx, []search.JobDocument{{ID: 1}}, []int64{2})
}
func (p pilotWaves) DeleteBatch(ctx context.Context, _ []int64) (searchdrain.Wait, error) {
	return p.del.writeRemovals(ctx, []int64{3}, []int64{4}, []int64{5})
}

type pilotStore struct {
	ids                []int64
	completed, charged int
}

func (s *pilotStore) Claim(context.Context, int, int) ([]searchdrain.Claimed, error) {
	var wave []searchdrain.Claimed
	for _, id := range s.ids {
		wave = append(wave, searchdrain.Claimed{JobID: id, OutboxID: id})
	}
	s.ids = nil
	return wave, nil
}
func (*pilotStore) Jobs(context.Context, []int64) ([]db.Job, error) {
	return []db.Job{{ID: 1}, {ID: 2}}, nil
}
func (s *pilotStore) Complete(_ context.Context, items []searchdrain.Claimed) error {
	s.completed += len(items)
	return nil
}
func (s *pilotStore) Fail(context.Context, int64, string, int) (bool, error) {
	s.charged++
	return false, nil
}

func TestRollbackBothOutboxes(t *testing.T) {
	t.Setenv("FACETD_ROLLBACK_URL", "")
	t.Setenv("FACETD_URL", "bad://[invalid")
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "127.0.0.1:0")
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	for _, tc := range []struct{ primary, mirror string }{
		{"", ""}, {"", "async"}, {"failed", ""}, {"", "failed"}, {"", "canceled"}, {"", "missing"}, {"", "mismatch"}, {"", "refused"}, {"", "redirect"},
	} {
		t.Run(tc.primary+"-"+tc.mirror, func(t *testing.T) {
			var live, mirror pilotEngine
			primary := live.serve(t, "live", tc.primary)
			t.Setenv("MEILI_ROLLBACK_URL", mirror.serve(t, "backup", tc.mirror))
			client, r, err := drainClients(t.Context(), primary, "live")
			if err != nil {
				t.Fatal(err)
			}
			status := 200
			fc, bodies, closeFacetd := fakeFacetd(t, &status, 0)
			defer closeFacetd()
			fd := &facetdMirror{client: fc, queue: &fakeQueue{}, timeout: time.Second}
			waves := pilotWaves{
				ix:  searchIndexer{client: client, mirror: fd, rollback: r},
				del: facetDeleter{client: client, mirror: fd, rollback: r},
			}
			ix, del := &pilotStore{ids: []int64{1, 2}}, &pilotStore{ids: []int64{3, 4, 5}}
			_, _, err = searchdrain.Drain(t.Context(), searchdrain.Runner{Store: ix, Indexer: waves},
				searchdrain.DeletionRunner{Store: del, Deleter: waves}, searchdrain.RunOptions{BatchSize: 10, LeaseSeconds: 600, CallTimeout: time.Second})
			if err != nil || ix.charged+del.charged != 0 {
				t.Fatalf("drain: %v, charged %d", err, ix.charged+del.charged)
			}
			if tc.primary != "" || tc.mirror != "" && tc.mirror != "async" {
				if !r.failed || ix.completed+del.completed != 0 || len(*bodies) != 0 {
					t.Fatal("unconfirmed wave advanced")
				}
				return
			}
			if r.failed || ix.completed != 2 || del.completed != 3 || len(*bodies) != 0 {
				t.Fatal("expected confirmed outboxes without a facetd write")
			}
			for _, e := range []*pilotEngine{&live, &mirror} {
				e.mu.Lock()
				defer e.mu.Unlock()
				if e.polls != 5 || len(e.bodies) != 5 {
					t.Fatalf("writes %d polls %d", len(e.bodies), e.polls)
				}
				for i, want := range []string{"is_closed", "is_duplicate", `["5"]`, "is_closed", `"id":1`} {
					if !strings.Contains(e.bodies[i], want) {
						t.Errorf("wrong operation %d", i)
					}
				}
			}
			if live.bodies[4] != mirror.bodies[4] {
				t.Fatal("changed document projection")
			}
		})
	}
}

func TestSearchDBReplacesFacetd(t *testing.T) {
	for _, url := range []string{"http://127.0.0.1:9999", "bad://[invalid"} {
		t.Setenv("FACETD_URL", url)
		t.Setenv("FACETD_WRITE_TIMEOUT", "malformed")
		t.Setenv("FREEHIRE_SEARCHDB", "1")
		setup, err := newFacetd(nil)
		if err != nil || setup.client != nil || setup.mirror() != nil || setup.q != nil {
			t.Fatal("SearchDB inherited facetd configuration")
		}
		setup.retry(t.Context(), nil, searchdrain.RunOptions{})
		setup.mirror().Apply(t.Context(), search.FacetdWrite{Delete: []int64{5}})

		t.Setenv("FREEHIRE_SEARCHDB", "0")
		if _, err := newFacetd(nil); err == nil {
			t.Fatal("classic drain must validate timeout")
		}
	}
	t.Setenv("FREEHIRE_SEARCHDB", "")
	t.Setenv("FACETD_WRITE_TIMEOUT", "10s")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/write" {
			t.Errorf("unexpected facetd path %s", r.URL.Path)
		}
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"generation":1}`)
	}))
	defer server.Close()
	t.Setenv("FACETD_URL", server.URL)
	setup, err := newFacetd(nil)
	if err != nil || setup.mirror() == nil {
		t.Fatal("classic mirror disabled")
	}
	setup.mirror().Apply(t.Context(), search.FacetdWrite{Delete: []int64{5}})
	if calls.Load() != 1 {
		t.Fatalf("classic facetd writes %d", calls.Load())
	}
}

func TestRollbackFacetdConfig(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	var live, mirror pilotEngine
	primary := live.serve(t, "live", "")
	target := mirror.serve(t, "backup", "")
	t.Setenv("MEILI_ROLLBACK_URL", target)
	var requests atomic.Int32
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		_, _ = fmt.Fprint(w, `{"ready":false}`)
	}))
	defer legacy.Close()
	t.Setenv("FACETD_URL", legacy.URL)
	t.Setenv("FACETD_WRITE_TIMEOUT", "invalid")
	t.Setenv("FACETD_ROLLBACK_URL", legacy.URL)
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "0")
	_, r, err := drainClients(t.Context(), primary, "live")
	if err != nil || r != nil || requests.Load() != 0 {
		t.Fatal("disabled rollback contacted facetd")
	}
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("FACETD_ROLLBACK_URL", "")
	_, r, err = drainClients(t.Context(), primary, "live")
	if err != nil || r == nil || r.facets != nil || requests.Load() != 0 {
		t.Fatal("two-engine pilot inherited FACETD_URL")
	}
	for _, raw := range []string{"bad://[invalid", "http://example.org", primary + "/", target, legacy.URL + "/write", "http://secret@localhost", legacy.URL} {
		t.Setenv("FACETD_ROLLBACK_URL", raw)
		_, _, err := drainClients(t.Context(), primary, "live")
		if err == nil || !strings.Contains(err.Error(), "FACETD_ROLLBACK_URL") || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid facetd preflight: %v", err)
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("facetd requests=%d", requests.Load())
	}
}

type pilotRetryState struct {
	fakeRetryStore
	pending, dead int64
	err           error
}

func (s *pilotRetryState) Stats(context.Context) (int64, int64, error) {
	return s.pending, s.dead, s.err
}

func TestRollbackFacetdRefusesOldRetries(t *testing.T) {
	ctx := t.Context()
	for _, r := range []*rollbackWrites{nil, {}} {
		if err := r.checkFacetQueue(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	r := &rollbackWrites{facets: &facetdMirror{}}
	for _, s := range []*pilotRetryState{{pending: 1}, {dead: 1}, {err: io.ErrUnexpectedEOF}} {
		if err := r.checkFacetQueue(ctx, s); err == nil || s.claims != 0 {
			t.Fatalf("old retry check: err=%v, claims=%d", err, s.claims)
		}
	}
	if err := r.checkFacetQueue(ctx, &pilotRetryState{}); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackFacetdRequiresAllReceipts(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("FACETD_URL", "bad://[ignored")
	t.Setenv("FACETD_WRITE_TIMEOUT", "invalid")
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	for _, tc := range []struct {
		primary, backup, facet string
		writes, acks           int
	}{
		{"", "async", "ok", 2, 5},
		{"failed", "", "ok", 0, 0},
		{"", "failed", "ok", 0, 0},
		{"", "", "rejected", 1, 0},
		{"", "", "redirect", 1, 0},
		{"", "", "unavailable", 1, 0},
		{"", "", "empty receipt", 1, 0},
		{"", "", "zero generation", 1, 0},
		{"", "", "second failed", 2, 3},
	} {
		t.Run(tc.primary+"-"+tc.backup+"-"+tc.facet, func(t *testing.T) {
			var live, mirror pilotEngine
			primary := live.serve(t, "live", tc.primary)
			t.Setenv("MEILI_ROLLBACK_URL", mirror.serve(t, "backup", tc.backup))
			var writes atomic.Int32
			fd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "" {
					t.Error("sent an engine key to facetd")
				}
				if req.Method == http.MethodGet && req.URL.Path == "/ready" {
					_, _ = fmt.Fprint(w, `{"ready":true}`)
					return
				}
				if req.Method != http.MethodPost || req.URL.Path != "/write" {
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
					http.NotFound(w, req)
					return
				}
				n := writes.Add(1)
				want := 3
				body, _ := io.ReadAll(req.Body)
				fragments := []string{`"close":[3]`, `"duplicate":[4]`, `"delete":[5]`}
				if n == 2 {
					want = 5
					fragments = []string{`"id":1`, `"delete":[2]`}
				}
				for _, part := range fragments {
					if !strings.Contains(string(body), part) {
						t.Errorf("missing operation %s", part)
					}
				}
				for _, e := range []*pilotEngine{&live, &mirror} {
					e.mu.Lock()
					if e.polls < want {
						t.Errorf("facetd write before both receipts: polls=%d, want %d", e.polls, want)
					}
					e.mu.Unlock()
				}
				switch tc.facet {
				case "rejected":
					http.Error(w, "private response", http.StatusBadRequest)
					return
				case "redirect":
					http.Redirect(w, req, "/wrong", http.StatusTemporaryRedirect)
					return
				case "unavailable":
					http.Error(w, "private response", http.StatusServiceUnavailable)
					return
				case "empty receipt":
					_, _ = fmt.Fprint(w, `{}`)
					return
				case "zero generation":
					_, _ = fmt.Fprint(w, `{"generation":0}`)
					return
				case "second failed":
					if n == 2 {
						http.Error(w, "retry", http.StatusInternalServerError)
						return
					}
				}
				_, _ = fmt.Fprintf(w, `{"generation":%d}`, n)
			}))
			defer fd.Close()
			t.Setenv("FACETD_ROLLBACK_URL", fd.URL+"/")
			c, r, err := drainClients(t.Context(), primary, "live")
			if err != nil {
				t.Fatal(err)
			}
			classic, err := newFacetd(nil)
			if err != nil || classic.mirror() != nil {
				t.Fatal("pilot armed the classic mirror")
			}
			classic.retry(t.Context(), nil, searchdrain.RunOptions{})
			ix, del := &pilotStore{ids: []int64{1, 2}}, &pilotStore{ids: []int64{3, 4, 5}}
			waves := pilotWaves{ix: searchIndexer{client: c, rollback: r}, del: facetDeleter{client: c, rollback: r}}
			_, _, err = searchdrain.Drain(t.Context(), searchdrain.Runner{Store: ix, Indexer: waves}, searchdrain.DeletionRunner{Store: del, Deleter: waves}, searchdrain.RunOptions{BatchSize: 10, LeaseSeconds: 600, CallTimeout: time.Second, Stop: func() bool { return r.failed }})
			if err != nil || r.failed != (tc.acks != 5) || int(writes.Load()) != tc.writes || ix.completed+del.completed != tc.acks || ix.charged+del.charged != 0 {
				t.Fatalf("drain=%v failed=%t writes=%d completed=%d charged=%d", err, r.failed, writes.Load(), ix.completed+del.completed, ix.charged+del.charged)
			}
		})
	}
}

func TestPilotDirectChanges(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	t.Setenv("FACETD_ROLLBACK_URL", "")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "127.0.0.1:0")
	for _, tc := range []struct{ live, mirror string }{{"", ""}, {"failed", ""}, {"", "failed"}, {"missing", ""}, {"", "mismatch"}} {
		t.Run(tc.live+"-"+tc.mirror, func(t *testing.T) {
			var live, mirror pilotEngine
			t.Setenv("MEILI_ROLLBACK_URL", mirror.serve(t, "backup", tc.mirror))
			ctx := t.Context()
			w, err := search.NewJobWriters(ctx, live.serve(t, "primary", tc.live), "primary")
			if err != nil {
				t.Fatal(err)
			}
			wantErr := tc.live != "" || tc.mirror != ""
			if err := w.SetViewCounts(ctx, map[int64]int64{7: 31}); (err != nil) != wantErr {
				t.Fatalf("views: %v", err)
			}
			if _, err := w.ExpireFresh(ctx, time.Unix(1700000000, 0)); (err != nil) != wantErr {
				t.Fatalf("expiry: %v", err)
			}
			for i, e := range []*pilotEngine{&live, &mirror} {
				e.mu.Lock()
				defer e.mu.Unlock()
				wantPolls := 2
				if [2]string{tc.live, tc.mirror}[i] == "missing" {
					wantPolls = 0 // No task UID to poll.
				}
				if e.polls != wantPolls || len(e.bodies) != 2 || !strings.Contains(e.bodies[0], `"view_count":31`) || !strings.Contains(e.bodies[1], "stale") {
					t.Fatalf("expected two writes and %d polls, got %d polls, %v", wantPolls, e.polls, e.bodies)
				}
			}
			if live.bodies[1] != mirror.bodies[1] {
				t.Fatal("expiry cutoffs differ")
			}
		})
	}
}
