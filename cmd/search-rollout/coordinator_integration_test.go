//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/rollout"
)

// The coordinator needs just the control plane. Keep independent state for
// each engine so sending a fence to the wrong endpoint is observable.
type coordPeer struct {
	mu                    sync.Mutex
	key                   string
	caps                  rollout.Capabilities
	down, rebuild, refuse bool
}

func (p *coordPeer) change(fn func(*coordPeer)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(p)
}

func (p *coordPeer) snapshot() rollout.Capabilities {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.caps
}

func (p *coordPeer) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case req.Header.Get("Authorization") != "Bearer "+p.key:
		w.WriteHeader(http.StatusUnauthorized)
	case p.down:
		w.WriteHeader(http.StatusServiceUnavailable)
	case req.Method == http.MethodGet && req.URL.Path == "/capabilities":
		_ = json.NewEncoder(w).Encode(p.caps)
	case req.Method == http.MethodGet && req.URL.Path == "/indexes/jobs_rebuild/drain-position":
		if !p.rebuild {
			http.NotFound(w, req)
		}
	case req.URL.Path == "/fence":
		var f struct{ Token uint64 }
		if json.NewDecoder(req.Body).Decode(&f) != nil || f.Token == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if p.refuse || f.Token < p.caps.Fence || f.Token <= p.caps.Retired {
			w.WriteHeader(http.StatusConflict)
			return
		}
		switch req.Method {
		case http.MethodPost:
			p.caps.Fence = f.Token
		case http.MethodDelete:
			p.caps.Fence = 0
			p.caps.Retired = f.Token
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	default:
		http.NotFound(w, req)
	}
}

type coordRig struct {
	t    *testing.T
	ctx  context.Context
	c    *coordinator
	a, b *coordPeer
	out  bytes.Buffer
}

func coordFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func coordNew(t *testing.T) *coordRig {
	t.Helper()
	r := &coordRig{t: t, ctx: t.Context(), a: &coordPeer{}, b: &coordPeer{}}
	releases := map[string]rollout.Release{}
	for name, p := range map[string]*coordPeer{"a": r.a, "b": r.b} {
		p.key = "test-" + name
		env := "COORD_KEY_" + strings.ToUpper(name)
		t.Setenv(env, p.key)
		r.ok(json.Unmarshal([]byte(`{"projection":{"jobs":{"filterable":["city"],"sortable":["salary"]}}}`), &p.caps))
		p.caps.Engine = "test"
		p.caps.Version = name
		p.caps.GuardDrain = true
		p.caps.Features = []string{
			"write_fence", "unfenced_epoch", "process_identity", "drain_guard",
			"drain_audit", "rebuild_publish", "numeric_facets", "empty_null_filters",
		}
		p.caps.State.ID = name
		p.caps.State.Tasks = 10
		p.caps.State.Opened = 10
		p.caps.Instance = "process-" + name
		p.caps.RegistrySHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte("Go\nSQL")))
		srv := httptest.NewServer(p)
		t.Cleanup(srv.Close)
		dir := t.TempDir()
		releases[name] = rollout.Release{
			HTTP: srv.URL, Native: name + ":9000", KeyEnv: env,
			Registry:     coordFile(t, dir, "skills.go", "var registry = []string{\n\"Go\",\n\"SQL\",\n}"),
			Engine:       coordFile(t, dir, "engine", "engine-"+name),
			EngineSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("engine-"+name))),
			App:          coordFile(t, dir, "app", "app-"+name),
			AppSHA256:    fmt.Sprintf("%x", sha256.Sum256([]byte("app-"+name))),
		}
	}
	r.c = &coordinator{pool: testdb.Pool(t), manifest: rollout.Manifest{Releases: releases}, out: &r.out, heartbeat: time.Minute}
	return r
}

func (r *coordRig) ok(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *coordRig) refuse(err error, reason string) {
	r.t.Helper()
	if err == nil || !strings.Contains(err.Error(), reason) {
		r.t.Fatalf("want refusal containing %q, got %v", reason, err)
	}
}

func (r *coordRig) exec(query string, args ...any) {
	r.t.Helper()
	_, err := r.c.pool.Exec(r.ctx, query, args...)
	r.ok(err)
}

func (r *coordRig) state() rollout.State {
	r.t.Helper()
	s, err := rollout.Load(r.ctx, r.c.pool)
	r.ok(err)
	return s
}

func (r *coordRig) status() status {
	r.t.Helper()
	r.out.Reset()
	r.ok(r.c.status(r.ctx))
	var got status
	r.ok(json.Unmarshal(r.out.Bytes(), &got))
	return got
}

// Record the result a follower would report for its own release. The pause
// and the new boundary both use PostgreSQL time.
func (r *coordRig) attest() {
	r.t.Helper()
	r.exec(`UPDATE searchdb_target t SET built=true, state_id=t.release, state_instance='process-'||t.release,
		state_tasks=10, attested_epoch=s.epoch, attested_seq=42, heartbeat_at=clock_timestamp(),
		boundary_at=greatest(clock_timestamp(),s.stepped_at+interval '1 microsecond')
		FROM searchdb_rollout s WHERE t.release=s.candidate`)
}

func (r *coordRig) start() {
	r.t.Helper()
	r.ok(r.c.init(r.ctx, "a"))
	r.ok(r.c.prepare(r.ctx, "b"))
	r.attest()
	r.exec(`UPDATE searchdb_target SET audit_passes=1, companies_built_at=clock_timestamp(),
		suggestions_built_at=clock_timestamp() WHERE release='b'`)
	for _, n := range []int{0, 1, 10, 50, 100} {
		r.ok(r.c.share(r.ctx, n, thresholds{}))
	}
}

func TestCoordPrepareAndCanary(t *testing.T) {
	r := coordNew(t)
	c, ctx := r.c, r.ctx
	r.refuse(c.init(ctx, "unknown"), "not in the manifest")
	r.ok(c.init(ctx, "a"))
	r.refuse(c.init(ctx, "b"), "already initialised")
	r.refuse(c.share(ctx, 0, thresholds{}), "no canary")
	r.exec(`INSERT INTO search_delete_outbox(job_id, failed_at) VALUES (501,clock_timestamp())`)
	r.ok(c.prepare(ctx, "b"))
	r.refuse(c.detach(ctx), "finish the upgrade first")
	got := r.status()
	if !got.State.Fenced || got.State.Candidate != "b" || got.State.Phase != rollout.Preparing ||
		!got.Targets["a"].Capture || !got.Targets["b"].Capture || got.Pending["b"].Removals != 1 ||
		!strings.Contains(got.Unfit, "not built") {
		t.Fatalf("unexpected capture status: %+v", got)
	}
	for _, p := range []*coordPeer{r.a, r.b} {
		if f := p.snapshot().Fence; f != rollout.EpochToken(1) {
			t.Fatalf("initial fence = %d", f)
		}
	}
	r.refuse(c.share(ctx, 3, thresholds{}), "share must be")
	r.refuse(c.share(ctx, 1, thresholds{}), "start with share 0")
	r.refuse(c.share(ctx, 0, thresholds{}), "not built")
	r.attest()
	r.ok(c.prepare(ctx, "b"))
	if got := r.status(); !got.Targets["b"].Built || got.Pending["b"].Changes != 1 {
		t.Fatalf("prepare lost progress: %+v", got)
	}
	r.refuse(c.share(ctx, 0, thresholds{}), "companies are older")
	r.exec("UPDATE searchdb_target SET companies_built_at=clock_timestamp(), suggestions_built_at=clock_timestamp() WHERE release='b'")
	r.ok(c.share(ctx, 0, thresholds{}))
	r.refuse(c.prepare(ctx, "b"), "finish it first")
	r.refuse(c.share(ctx, 1, thresholds{}), "full audit")
	r.exec("UPDATE searchdb_target SET audit_passes=1 WHERE release='b'")
	r.refuse(c.share(ctx, 10, thresholds{}), "step one at a time")
	r.refuse(c.share(ctx, 1, thresholds{minRequests: 1}), "hold at 0%")
	r.exec("UPDATE searchdb_rollout SET withdrawn=true, note='comparison failed'")
	r.refuse(c.share(ctx, 1, thresholds{}), "comparison failed")
	r.ok(c.share(ctx, 0, thresholds{}))
	r.ok(c.share(ctx, 1, thresholds{}))
	if s := r.state(); s.Withdrawn || s.Note != "" || s.Share != 1 || s.Writer != "a" {
		t.Fatalf("bad canary route: %+v", s)
	}
}

func TestCoordCheckArtifactsAndProtocol(t *testing.T) {
	r := coordNew(t)
	c, ctx := r.c, r.ctx
	r.ok(c.init(ctx, "a"))
	r.refuse(c.prepare(ctx, "a"), "same release")
	r.refuse(c.prepare(ctx, "unknown"), "not in the manifest")
	a, b := c.manifest.Releases["a"], c.manifest.Releases["b"]
	b.EngineSHA256 = "wrong"
	b.App = filepath.Join(t.TempDir(), "missing")
	b.Native = a.Native
	b.Requires = []string{"new-client-feature"}
	c.manifest.Releases["b"] = b
	r.b.change(func(p *coordPeer) {
		p.caps.State.ID = "a"
		p.caps.GuardDrain = false
		p.caps.ReadOnly = true
		p.caps.Projection = nil
		p.caps.RegistrySHA256 = "different"
	})
	err := c.prepare(ctx, "b")
	for _, reason := range []string{
		"b engine binary", "b app binary", "endpoints", "a features", "b features",
		"b mode", "b registry", "state: separate", "skill registry", "filter city", "sort salary",
	} {
		r.refuse(err, reason)
	}
	if s := r.state(); s.Active() || s.Fenced || r.a.snapshot().Fence != 0 || r.b.snapshot().Fence != 0 {
		t.Fatalf("failed preflight touched the live route: %+v", s)
	}
	t.Setenv(b.KeyEnv, "")
	r.refuse(c.prepare(ctx, "b"), "set "+b.KeyEnv)
	t.Setenv(b.KeyEnv, "test-a")
	r.refuse(c.prepare(ctx, "b"), "distinct engine keys")
}

func TestCoordCheckSchemaBothDirections(t *testing.T) {
	r := coordNew(t)
	m := r.c.manifest
	a, b := m.Releases["a"], m.Releases["b"]
	a.Migrations = t.TempDir()
	m.Releases["a"] = a
	checkPair := func(from, to string) string {
		return strings.Join(check(r.ctx, r.c.pool, m, from, to).failed(), "\n")
	}
	if got := checkPair("a", "b"); !strings.Contains(got, "declare migrations for both") {
		t.Fatal(got)
	}
	b.Migrations = t.TempDir()
	m.Releases["b"] = b
	if got := checkPair("a", "b"); !strings.Contains(got, "schema_migrations") {
		t.Fatalf("missing migration history: %q", got)
	}
	r.exec("CREATE TABLE schema_migrations (version text PRIMARY KEY)")
	if got := checkPair("a", "b"); !strings.Contains(got, "no migrations in "+a.Migrations) {
		t.Fatalf("empty source migrations: %q", got)
	}
	coordFile(t, a.Migrations, "001.sql", "ALTER TABLE jobs DROP COLUMN old")
	if got := checkPair("a", "b"); !strings.Contains(got, "no migrations in "+b.Migrations) {
		t.Fatalf("empty destination migrations: %q", got)
	}
	coordFile(t, b.Migrations, "001.sql", "ALTER TABLE jobs DROP COLUMN old")
	coordFile(t, b.Migrations, "002.sql", "-- truncate jobs\n/* drop column x */ ALTER TABLE jobs ADD COLUMN x int")
	r.exec("INSERT INTO schema_migrations VALUES ('001.sql')")
	if got := checkPair("a", "b"); got != "migrations: not applied: [002.sql]" {
		t.Fatalf("pending migration: %q", got)
	}
	r.exec("INSERT INTO schema_migrations VALUES ('002.sql')")
	if got := checkPair("a", "b"); got != "" {
		t.Fatalf("additive schema rejected: %s", got)
	}
	coordFile(t, b.Migrations, "003.sql", "ALTER TABLE jobs ALTER COLUMN x TYPE bigint")
	r.exec("INSERT INTO schema_migrations VALUES ('003.sql')")
	for _, pair := range [][2]string{{"a", "b"}, {"b", "a"}} {
		if got := checkPair(pair[0], pair[1]); !strings.Contains(got, "003.sql (ALTER COLUMN x TYPE)") {
			t.Fatalf("%v did not catch incompatible change: %s", pair, got)
		}
	}
}

func TestCoordRegistryPreflight(t *testing.T) {
	r := coordNew(t)
	r.ok(r.c.init(r.ctx, "a"))
	b := r.c.manifest.Releases["b"]
	for _, content := range []string{
		"", "var registry = []string{", "var registry = []string{\nnot-a-string\n}",
		"var registry = []string{\n\"SQL\",\n\"Go\",\n}",
	} {
		b.Registry = coordFile(t, t.TempDir(), "skills.go", content)
		r.c.manifest.Releases["b"] = b
		r.refuse(r.c.prepare(r.ctx, "b"), "b registry")
	}
	if s := r.state(); s.Fenced || s.Active() {
		t.Fatalf("capture started despite bad registry: %+v", s)
	}
}

func TestCoordPrepareRefusesUnsafeFence(t *testing.T) {
	r := coordNew(t)
	c, ctx := r.c, r.ctx
	r.a.change(func(p *coordPeer) { p.down = true })
	r.ok(c.init(ctx, "a"))
	if !strings.Contains(r.out.String(), "warning: cannot ask a") {
		t.Fatal("no warning about unavailable writer")
	}
	r.a.change(func(p *coordPeer) { p.down = false; p.caps.Fence = rollout.EpochToken(4) + 9 })
	r.refuse(c.prepare(ctx, "b"), "fenced for a later epoch")
	r.ok(c.init(ctx, "a"))
	if s := r.state(); s.Epoch != 5 || !s.Fenced {
		t.Fatalf("failed to recover writer epoch: %+v", s)
	}
	r.b.change(func(p *coordPeer) { p.caps.Retired = rollout.EpochToken(5) })
	r.refuse(c.prepare(ctx, "b"), "refuses epoch 5 since a detach")
	// A replacement standby can fence at this epoch. Exercise retries on each
	// side of the writer lock and then a pending online index publication.
	r.b.change(func(p *coordPeer) { p.caps.Retired = 0; p.refuse = true })
	r.refuse(c.prepare(ctx, "b"), "fence b")
	r.b.change(func(p *coordPeer) { p.refuse = false })
	r.a.change(func(p *coordPeer) { p.refuse = true })
	r.refuse(c.prepare(ctx, "b"), "fence a")
	r.a.change(func(p *coordPeer) { p.refuse = false; p.rebuild = true })
	r.refuse(c.prepare(ctx, "b"), "holds a rebuilt jobs index")
	if s := r.state(); s.Active() || !s.Fenced || s.Writer != "a" {
		t.Fatalf("bad route after refusal: %+v", s)
	}
	r.a.change(func(p *coordPeer) { p.rebuild = false })
	r.ok(c.prepare(ctx, "b"))
	if got := r.status(); !got.Targets["b"].Capture || got.State.Epoch != 5 {
		t.Fatalf("retry did not start capture: %+v", got)
	}
}

func TestCoordDetachRetiresAllGatewayTokens(t *testing.T) {
	r := coordNew(t)
	c, ctx := r.c, r.ctx
	r.start()
	r.refuse(c.finish(ctx, 2), "cannot finish")
	r.exec(`INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal)
		VALUES ('a',1001,1,1,true), ('b',1002,2,2,true)`)
	r.ok(c.finish(ctx, 1))
	got := r.status()
	if got.State.Active() || got.Targets["a"].Capture || got.Targets["b"].Capture ||
		got.Pending["a"].Changes != 1 || got.Pending["b"].Changes != 0 {
		t.Fatalf("unexpected marks after finish: %+v", got)
	}
	r.exec("INSERT INTO searchdb_hidden(job_id,revision) VALUES(1001,1)")
	r.refuse(c.detach(ctx), "1 hidden jobs")
	r.exec("UPDATE searchdb_hidden SET applied=true")
	r.exec("INSERT INTO searchdb_writes VALUES('gw',1,'a',4294967297,ARRAY[1001])")
	r.refuse(c.detach(ctx), "1 writes have an unknown outcome")
	r.exec("DELETE FROM searchdb_writes")
	features := r.a.snapshot().Features
	r.a.change(func(p *coordPeer) { p.caps.Features = nil })
	r.refuse(c.detach(ctx), "lacks unfenced_epoch")
	r.a.change(func(p *coordPeer) { p.caps.Features = features; p.refuse = true })
	r.refuse(c.detach(ctx), "lift the fence")
	if s := r.state(); s.Detached || !s.Fenced || s.Epoch != 2 {
		t.Fatalf("gateway lost write access during retry: %+v", s)
	}
	r.a.change(func(p *coordPeer) { p.refuse = false })
	r.ok(c.detach(ctx))
	if s := r.state(); !s.Detached || s.Fenced || s.Epoch != 3 {
		t.Fatalf("detach failed: %+v", s)
	}
	if caps := r.a.snapshot(); caps.Fence != 0 || caps.Retired != rollout.EpochToken(3)-1 {
		t.Fatalf("retired the wrong interval: %+v", caps)
	}
	r.ok(c.init(ctx, "a"))
	if s := r.state(); s.Detached || s.Fenced || s.Epoch != 3 {
		t.Fatalf("init did not resume at safe epoch: %+v", s)
	}
}
