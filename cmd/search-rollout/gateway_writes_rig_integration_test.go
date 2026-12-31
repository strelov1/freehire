//go:build integration

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/rollout"
)

const (
	writeCIKey   = "write-ci-gateway"
	writeCIEpoch = 3
)

type writeCICall struct {
	path, body string
	header     http.Header
}

// writeCIEngine plays one release's engine and keeps what the gateway sent it.
type writeCIEngine struct {
	server *httptest.Server
	mu     sync.Mutex
	caps   rollout.Capabilities
	calls  []writeCICall
	held   map[string][]int64 // documents by index; a missing index answers 404
	// answer, when set, handles a request first and reports that it did.
	answer func(w http.ResponseWriter, r *http.Request) bool
}

func writeCINewEngine(t *testing.T, name string) *writeCIEngine {
	t.Helper()
	e := &writeCIEngine{held: map[string][]int64{}}
	e.caps.Instance, e.caps.State.ID = "process-"+name, "state-"+name
	e.caps.State.Tasks, e.caps.State.Opened = 5, 5
	e.server = httptest.NewServer(e)
	t.Cleanup(e.server.Close)
	return e
}

func (e *writeCIEngine) set(change func(*writeCIEngine)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	change(e)
}

func (e *writeCIEngine) on(answer func(w http.ResponseWriter, r *http.Request) bool) {
	e.set(func(e *writeCIEngine) { e.answer = answer })
}

// fail answers every request for path with status and body.
func (e *writeCIEngine) fail(path string, status int, body string) {
	e.on(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != path {
			return false
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
		return true
	})
}

// sent lists the calls to path, in order; every call when path is empty.
func (e *writeCIEngine) sent(path string) []writeCICall {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(e.calls), func(c writeCICall) bool { return path != "" && c.path != path })
}

func (e *writeCIEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	e.mu.Lock()
	e.calls = append(e.calls, writeCICall{path: r.URL.Path, body: string(body), header: r.Header.Clone()})
	answer, caps := e.answer, e.caps
	e.mu.Unlock()
	if answer != nil && answer(w, r) {
		return
	}
	index, fetch := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/indexes/"), "/documents/fetch")
	switch {
	case r.URL.Path == "/capabilities":
		writeCIReply(w, http.StatusOK, caps)
	case r.URL.Path == "/fence":
		writeCIReply(w, http.StatusOK, map[string]any{})
	case strings.HasPrefix(r.URL.Path, "/tasks/"):
		writeCIReply(w, http.StatusOK, map[string]string{"status": "succeeded"})
	case fetch:
		e.fetch(w, index, body)
	default:
		writeCIReply(w, http.StatusAccepted, map[string]int{"taskUid": 5})
	}
}

func (e *writeCIEngine) fetch(w http.ResponseWriter, index string, body []byte) {
	var asked struct {
		IDs []int64 `json:"ids"`
	}
	e.mu.Lock()
	held, exists := e.held[index]
	e.mu.Unlock()
	if json.Unmarshal(body, &asked) != nil || !exists {
		writeCIReply(w, http.StatusNotFound, map[string]string{"code": "index_not_found"})
		return
	}
	results := []map[string]int64{}
	for _, id := range asked.IDs {
		if slices.Contains(held, id) {
			results = append(results, map[string]int64{"id": id})
		}
	}
	writeCIReply(w, http.StatusOK, map[string]any{"results": results})
}

func writeCIReply(w http.ResponseWriter, status int, body any) {
	data, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeCIRig is a gateway over a real database and two engines: a writes, b
// stands by.
type writeCIRig struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	g    *gateway
	a, b *writeCIEngine
}

func writeCINew(t *testing.T) *writeCIRig {
	t.Helper()
	r := &writeCIRig{t: t, ctx: t.Context(), pool: testdb.Pool(t), a: writeCINewEngine(t, "a"), b: writeCINewEngine(t, "b")}
	t.Setenv("WRITECI_KEY_A", "engine-a")
	t.Setenv("WRITECI_KEY_B", "engine-b")
	manifest := rollout.Manifest{Releases: map[string]rollout.Release{
		"a": {HTTP: r.a.server.URL, Native: "127.0.0.1:1", KeyEnv: "WRITECI_KEY_A"},
		"b": {HTTP: r.b.server.URL, Native: "127.0.0.1:1", KeyEnv: "WRITECI_KEY_B"},
	}}
	var err error
	r.g, err = newGateway(r.pool, r.pool, manifest, writeCIKey, gatewayOptions{refresh: 5 * time.Millisecond})
	r.must(err)
	return r
}

func (r *writeCIRig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *writeCIRig) exec(query string, args ...any) {
	r.t.Helper()
	_, err := r.pool.Exec(r.ctx, query, args...)
	r.must(err)
}

// writeCIValue reads one value. It only reports a failure, so an engine's
// handler may call it.
func writeCIValue[T any](r *writeCIRig, query string, args ...any) T {
	r.t.Helper()
	var value T
	if err := r.pool.QueryRow(context.Background(), query, args...).Scan(&value); err != nil {
		r.t.Errorf("%s: %v", query, err)
	}
	return value
}

func (r *writeCIRig) ids(query string, args ...any) []int64 {
	r.t.Helper()
	return writeCIValue[[]int64](r, "SELECT ARRAY("+query+")", args...)
}

// wantIDs compares what query returns with want, in any order.
func (r *writeCIRig) wantIDs(query string, want ...int64) {
	r.t.Helper()
	got := r.ids(query)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		r.t.Fatalf("%s = %v, want %v", query, got, want)
	}
}

func (r *writeCIRig) wantTrue(condition string) {
	r.t.Helper()
	if !writeCIValue[bool](r, "SELECT "+condition) {
		r.t.Fatalf("not true: %s", condition)
	}
}

// route installs the rollout row and both targets, capturing while an upgrade runs.
func (r *writeCIRig) route(phase string, fenced bool) {
	r.t.Helper()
	r.exec("INSERT INTO searchdb_rollout (writer, candidate, epoch, phase, fenced) VALUES ('a', 'b', $1, $2, $3)",
		writeCIEpoch, phase, fenced)
	r.exec("INSERT INTO searchdb_target (release, capture) VALUES ('a', $1), ('b', $1)", phase != rollout.Idle)
	r.must(r.g.reload(r.ctx))
}

// job inserts one open public posting.
func (r *writeCIRig) job(name string) int64 {
	r.t.Helper()
	var id int64
	r.must(r.pool.QueryRow(r.ctx, `INSERT INTO jobs (source, external_id, url, title, company, company_slug,
		description, public_slug, content_hash, role_fingerprint, cities, enrichment, category)
		VALUES ('writeci', $1::text, 'http://example.test/' || $1::text, 'Developer', 'Acme', 'acme', 'Builds things',
		$1::text, $1::text, $1::text, ARRAY['Lisbon'], '{}', 'backend') RETURNING id`, name).Scan(&id))
	return id
}

// send drives the gateway as a producer would; header holds name, value pairs.
func (r *writeCIRig) send(method, path, body string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(r.ctx, method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+writeCIKey)
	req.Header.Set("Content-Type", "application/json")
	for i := 1; i < len(header); i += 2 {
		req.Header.Set(header[i-1], header[i])
	}
	w := httptest.NewRecorder()
	r.g.handleHTTP(r.ctx, w, req)
	return w
}

func (r *writeCIRig) want(w *httptest.ResponseRecorder, status int, text string) {
	r.t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), text) {
		r.t.Fatalf("answer = %d %s, want %d with %q", w.Code, w.Body, status, text)
	}
}

// writeCIDocs is the body of a full write of ids.
func writeCIDocs(ids ...int64) string {
	docs := make([]string, len(ids))
	for i, id := range ids {
		docs[i] = fmt.Sprintf(`{"id":%d}`, id)
	}
	return "[" + strings.Join(docs, ",") + "]"
}
