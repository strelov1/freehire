//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// rig is one isolated rollout: its own database, two engines and a gateway, with
// four listed jobs that both engines hold and writer a initialised.
type rig struct {
	*blueGreen
	a, b *engineProc
	jobs []int64
	cKey string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	engineBin, rolloutBin := os.Getenv("FREEHIRE_NATIVE_BIN"), os.Getenv("FREEHIRE_ROLLOUT_BIN")
	drainBin, reindexBin := os.Getenv("FREEHIRE_DRAIN_BIN"), os.Getenv("FREEHIRE_REINDEX_BIN")
	if engineBin == "" || rolloutBin == "" || drainBin == "" || reindexBin == "" {
		t.Skip("set the FREEHIRE_{NATIVE,ROLLOUT,DRAIN,REINDEX}_BIN binaries")
	}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "")
	b := &blueGreen{t: t, ctx: t.Context(), dir: t.TempDir(), rolloutBin: rolloutBin, drainBin: drainBin,
		reindexBin: reindexBin, tracked: map[int64]bool{}}
	t.Cleanup(b.dumpLogs)
	b.pool = testdb.Pool(t)
	b.schema()
	r := &rig{blueGreen: b, a: b.engine("a", engineBin, rand.Text()), b: b.engine("b", engineBin, rand.Text()), cKey: rand.Text()}
	b.manifest = b.writeManifest("manifest.json", map[string]*engineProc{"a": r.a, "b": r.b}, nil)
	b.gatewayKey = rand.Text()
	b.env = append(os.Environ(),
		"DATABASE_URL="+b.pool.Config().ConnString(), "FREEHIRE_SEARCHDB=1", "FREEHIRE_NATIVE_ADDR=",
		"FREEHIRE_SEARCHDB_ROLLBACK=", "FREEHIRE_SEARCHDB_ONLINE=", "FACETD_URL=", "REDIS_URL=",
		"SEARCH_DRAIN_CALL_TIMEOUT_SECONDS=10", "SEARCH_DRAIN_LEASE_SECONDS=10", "REINDEX_MIN_FREE_GB=0",
		"BG_KEY_A="+r.a.key, "BG_KEY_B="+r.b.key, "BG_KEY_C="+r.cKey)

	b.ok(search.NewClient(r.a.url(), r.a.key).EnsureIndex(b.ctx))
	b.exec("INSERT INTO companies (slug, name, job_count) VALUES ('co-1', 'Company 1', 5), ('co-2', 'Company 2', 5)")
	for i, company := range []string{"co-1", "co-1", "co-2", "co-2"} {
		r.jobs = append(r.jobs, b.addJob(fmt.Sprintf("seed-%d", i), fmt.Sprintf("Engineer %d", i), company))
	}
	b.drainOnce("", r.a.url(), r.a.key, "-loaded-at=0")

	// The standby starts as a copy, so comparisons agree until a case poisons it.
	b.ok(search.NewClient(r.b.url(), r.b.key).EnsureIndex(b.ctx))
	var copies struct {
		Results []json.RawMessage `json:"results"`
	}
	b.ok(json.Unmarshal(r.engineCall(r.a, "/indexes/jobs/documents/fetch", `{"limit":100}`), &copies))
	data, err := json.Marshal(copies.Results)
	b.ok(err)
	r.engineCall(r.b, "/indexes/jobs/documents", string(data))
	// A guarded index answers reads once a drain confirms it: this copy stands
	// at the writer's position.
	r.confirm(r.b, r.a)
	b.eventually(10*time.Second, "the standby holds the writer's documents", func() string { return b.listingDiff(r.b) })

	b.coordinate(0, "init", "-writer", "a")
	b.startGateway()
	return r
}

// confirm reports e's jobs index reconciled up to like's drain position.
func (r *rig) confirm(e, like *engineProc) {
	r.t.Helper()
	var from, source map[string]any
	r.ok(json.Unmarshal(r.engineDo(http.MethodGet, e, "/indexes/jobs/drain-position", ""), &from))
	r.ok(json.Unmarshal(r.engineDo(http.MethodGet, like, "/indexes/jobs/drain-position", ""), &source))
	update, err := json.Marshal(map[string]any{"from": from, "ready": true, "source": source["source"],
		"seq": source["seq"], "after": 0, "offset": 0})
	r.ok(err)
	r.engineDo(http.MethodPut, e, "/indexes/jobs/drain-position", string(update))
}

func (r *rig) engineCall(e *engineProc, path, body string) []byte {
	r.t.Helper()
	return r.engineDo(http.MethodPost, e, path, body)
}

func (r *rig) engineDo(method string, e *engineProc, path, body string) []byte {
	r.t.Helper()
	req, err := http.NewRequestWithContext(r.ctx, method, e.url()+path, strings.NewReader(body))
	r.ok(err)
	req.Header.Set("Authorization", "Bearer "+e.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	r.ok(err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	r.ok(err)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		r.t.Fatalf("%s on %s: %d %s", path, e.name, resp.StatusCode, data)
	}
	return data
}

// poison gives the standby a document the source does not have, so any answer
// from it is visibly wrong and a comparison withdraws it.
func (r *rig) poison() {
	r.t.Helper()
	r.engineCall(r.b, "/indexes/jobs/documents", `[{"id":999999,"title":"Engineer Ghost","company_slug":"co-1"}]`)
	r.eventually(10*time.Second, "the standby holds the wrong document", func() string {
		if r.stillListed(r.b, 999999) == "" {
			return "not yet"
		}
		return ""
	})
}

// prepare captures changes for the standby and records what its follower would
// attest after a build and a clean audit.
func (r *rig) prepare() {
	r.t.Helper()
	r.coordinate(0, "prepare", "-candidate", "b")
	r.exec(`UPDATE searchdb_target SET built=true, attested_epoch=1, heartbeat_at=clock_timestamp()+interval '1 hour',
		audit_passes=1, companies_built_at=clock_timestamp(), suggestions_built_at=clock_timestamp() WHERE release='b'`)
}

// step moves the share through the CLI and waits for the gateway to see it.
func (r *rig) step(shares ...int) {
	r.t.Helper()
	for _, share := range shares {
		r.coordinate(0, "share", append([]string{strconv.Itoa(share)}, noGate...)...)
	}
	r.routed()
}

// canary leaves the standby serving every read.
func (r *rig) canary() {
	r.t.Helper()
	r.prepare()
	r.step(0, 1, 10, 50, 100)
}

// coordinatorWaiters counts commands queued for the coordinator lock.
const coordinatorWaiters = `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted
	AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`

// engineProxy stands in front of an engine and holds chosen requests.
type engineProxy struct {
	t     *testing.T
	url   string
	mu    sync.Mutex
	holds []*heldRequest
}

type heldRequest struct {
	match            func(*http.Request) bool
	answered         bool
	reached, proceed chan struct{}
	// Set by delay: the engine gets the request even if its sender is gone by
	// then, and reports its status.
	lose    chan struct{}
	status  chan int
	instead []int
}

func (r *rig) proxy(e *engineProc) *engineProxy {
	r.t.Helper()
	target, err := url.Parse(e.url())
	r.ok(err)
	p := &engineProxy{t: r.t}
	forward := httputil.NewSingleHostReverseProxy(target)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		held := p.take(req)
		if held == nil {
			forward.ServeHTTP(w, req)
			return
		}
		if held.lose != nil {
			held.keep(w, req, forward)
			return
		}
		answer := httptest.NewRecorder()
		if held.answered {
			forward.ServeHTTP(answer, req)
		}
		close(held.reached)
		<-held.proceed
		if !held.answered {
			forward.ServeHTTP(w, req)
			return
		}
		maps.Copy(w.Header(), answer.Header())
		w.WriteHeader(answer.Code)
		_, _ = w.Write(answer.Body.Bytes())
	}))
	r.t.Cleanup(server.Close)
	p.url = server.URL
	return p
}

func (p *engineProxy) take(req *http.Request) *heldRequest {
	p.mu.Lock()
	holds := slices.Clone(p.holds)
	p.mu.Unlock()
	for _, held := range holds {
		if !held.match(req) {
			continue
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if at := slices.Index(p.holds, held); at >= 0 {
			p.holds = slices.Delete(p.holds, at, at+1)
			return held
		}
		return nil
	}
	return nil
}

// hold keeps back the next request match accepts: before the engine sees it, or
// with answered, before the caller hears the answer. wait returns once it is
// held and release lets it go.
func (p *engineProxy) hold(match func(*http.Request) bool, answered bool) (wait, release func()) {
	held := &heldRequest{match: match, answered: answered, reached: make(chan struct{}), proceed: make(chan struct{})}
	p.mu.Lock()
	p.holds = append(p.holds, held)
	p.mu.Unlock()
	release = sync.OnceFunc(func() { close(held.proceed) })
	p.t.Cleanup(release)
	return p.arrival(held), release
}

func (p *engineProxy) arrival(held *heldRequest) func() {
	return func() {
		p.t.Helper()
		select {
		case <-held.reached:
		case <-time.After(30 * time.Second):
			p.t.Fatal("no request arrived to hold")
		}
	}
}

// delay keeps back the next request match accepts, as a network might: the
// engine gets it when deliver is called, even if its sender has died or given up
// meanwhile. lose breaks the sender's connection now, or answers it with
// instead, as a proxy that gave up would; deliver returns the engine's status.
func (p *engineProxy) delay(match func(*http.Request) bool, instead ...int) (wait, lose func(), deliver func() int) {
	held := &heldRequest{match: match, reached: make(chan struct{}), proceed: make(chan struct{}),
		lose: make(chan struct{}), status: make(chan int, 1), instead: instead}
	p.mu.Lock()
	p.holds = append(p.holds, held)
	p.mu.Unlock()
	release := sync.OnceFunc(func() { close(held.proceed) })
	p.t.Cleanup(release)
	return p.arrival(held), sync.OnceFunc(func() { close(held.lose) }), func() int {
		p.t.Helper()
		release()
		select {
		case status := <-held.status:
			return status
		case <-time.After(30 * time.Second):
			p.t.Fatal("the delayed request got no answer")
			return 0
		}
	}
}

// keep serves a delayed request: apart from the sender's context, so that the
// engine gets it whatever became of the sender.
func (held *heldRequest) keep(w http.ResponseWriter, req *http.Request, forward http.Handler) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	later := req.Clone(context.WithoutCancel(req.Context()))
	later.Body = io.NopCloser(bytes.NewReader(body))
	send := func() *httptest.ResponseRecorder {
		<-held.proceed
		answer := httptest.NewRecorder()
		forward.ServeHTTP(answer, later)
		held.status <- answer.Code
		return answer
	}
	close(held.reached)
	select {
	case <-held.lose:
		go send()
		if len(held.instead) == 0 {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(held.instead[0])
	case <-held.proceed:
		answer := send()
		maps.Copy(w.Header(), answer.Header())
		w.WriteHeader(answer.Code)
		_, _ = w.Write(answer.Body.Bytes())
	}
}

func request(method, path string) func(*http.Request) bool {
	return func(req *http.Request) bool { return req.Method == method && req.URL.Path == path }
}

// write sends a full jobs write as release a's producer and reports its status,
// or 0 when no answer came.
func (r *rig) write(documents string) <-chan int {
	done := make(chan int, 1)
	go func() {
		resp, _, err := r.gatewayRequest(http.MethodPost, "/indexes/jobs/documents", documents,
			map[string]string{rollout.ReleaseHeader: "a"})
		if err != nil {
			done <- 0
			return
		}
		done <- resp.StatusCode
	}()
	return done
}

// document is the writer's copy of a job, as a producer would send it.
func (r *rig) document(id int64) string {
	r.t.Helper()
	var found struct {
		Results []json.RawMessage `json:"results"`
	}
	r.ok(json.Unmarshal(r.engineCall(r.a, "/indexes/jobs/documents/fetch", fmt.Sprintf(`{"ids":[%d]}`, id)), &found))
	data, err := json.Marshal(found.Results)
	r.ok(err)
	return string(data)
}

// fence is the highest fence token e has taken.
func (r *rig) fence(e *engineProc) uint64 {
	r.t.Helper()
	var caps rollout.Capabilities
	r.ok(json.Unmarshal(r.engineDo(http.MethodGet, e, "/capabilities", ""), &caps))
	return caps.Fence
}
