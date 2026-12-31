//go:build integration

package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/suggest"
)

// The processes of the rehearsal: engines, gateway, coordinator and drains.

type blueGreen struct {
	t                                *testing.T
	ctx                              context.Context
	pool                             *pgxpool.Pool
	dir                              string
	rolloutBin, drainBin, reindexBin string
	manifest                         string
	env                              []string
	gatewayKey, gatewayURL           string
	gateway                          *child
	nativeAddr, oldKey               string
	traffic                          *traffic
	children                         []*child
	mu                               sync.Mutex
	// Jobs the scenario changes, compared one by one; the bulk only by count.
	tracked map[int64]bool
	bulk    int
	// slack stretches every wait for a larger catalog.
	slack time.Duration
}

// wait is a coordinator timeout for this catalog size.
func (b *blueGreen) wait(base time.Duration) string { return (base + b.slack).String() }

// addBulk inserts and queues the jobs that only add size, with descriptions of
// about 2 KB drawn from 5000 words.
func (b *blueGreen) addBulk() {
	b.t.Helper()
	if b.bulk == 0 {
		return
	}
	b.exec(`INSERT INTO jobs (source, external_id, url, title, company, company_slug, description,
			public_slug, content_hash, role_fingerprint, cities, enrichment, category)
		SELECT 'bulk', 'bulk-' || n, 'http://example.test/' || n, 'Bulk Developer ' || n, 'Acme', 'co-' || (n % 6),
			(SELECT string_agg('w' || abs(hashtext(n || ':' || i)::bigint) % 5000, ' ') FROM generate_series(1, 320) i),
			'bulk-' || n, 'h-bulk-' || n, 'fp-bulk-' || n, ARRAY['Lisbon'], '{}', 'backend'
		FROM generate_series(1, $1) n`, b.bulk)
	b.exec("INSERT INTO search_outbox (job_id, job_posted_at) SELECT id, COALESCE(posted_at, created_at) FROM jobs WHERE source='bulk'")
}

// measure logs how long a step took and what each engine holds afterwards.
func (b *blueGreen) measure(step string, since time.Time, engines ...*engineProc) {
	b.t.Helper()
	line := fmt.Sprintf("measured %d jobs, %s after %s", b.bulk+30, step, time.Since(since).Round(time.Millisecond))
	for _, e := range engines {
		var disk int64
		_ = filepath.WalkDir(e.state, func(_ string, d fs.DirEntry, err error) error { //nolint:gosec // the test's own state directory
			if err == nil && !d.IsDir() {
				if info, err := d.Info(); err == nil {
					disk += info.Size()
				}
			}
			return nil
		})
		rss, _ := exec.CommandContext(context.Background(), "ps", "-o", "rss=", "-p", strconv.Itoa(e.process.cmd.Process.Pid)).Output() //nolint:gosec // the test's own process
		kib, _ := strconv.Atoi(strings.TrimSpace(string(rss)))
		line += fmt.Sprintf("; %s %d MiB on disk, %d MiB RSS", e.name, disk>>20, kib>>10)
	}
	b.t.Log(line)
}

func (b *blueGreen) ok(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *blueGreen) exec(sql string, args ...any) {
	b.t.Helper()
	_, err := b.pool.Exec(b.ctx, sql, args...)
	b.ok(err)
}

// claimAs claims every queued row the way the release's drain does.
func (b *blueGreen) claimAs(release string) {
	b.t.Helper()
	b.ok(pgx.BeginFunc(b.ctx, b.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(b.ctx, "SELECT set_config('freehire.searchdb_release', $1, true)", release); err != nil {
			return err
		}
		tag, err := tx.Exec(b.ctx, "UPDATE search_outbox SET claimed_at=now()")
		if err == nil && tag.RowsAffected() == 0 {
			err = errors.New("nothing queued to claim")
		}
		return err
	}))
}

func (b *blueGreen) count(sql string, args ...any) int {
	b.t.Helper()
	var n int
	b.ok(b.pool.QueryRow(b.ctx, sql, args...).Scan(&n))
	return n
}

func (b *blueGreen) eventually(timeout time.Duration, what string, check func() string) {
	b.t.Helper()
	deadline := time.Now().Add(timeout + b.slack)
	for {
		reason := check()
		if reason == "" {
			return
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("%s: %s", what, reason)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// schema records the migrations testdb applied, as FreeHire's migration runner
// does.
func (b *blueGreen) schema() {
	names, err := filepath.Glob("../../migrations/*.sql")
	b.ok(err)
	if len(names) == 0 {
		b.t.Fatal("no migrations")
	}
	for i := range names {
		names[i] = filepath.Base(names[i])
	}
	b.exec("CREATE TABLE schema_migrations (version text PRIMARY KEY)")
	b.exec("INSERT INTO schema_migrations SELECT unnest($1::text[])", names)
}

// child is one process under test with its log.
type child struct {
	name   string
	cmd    *exec.Cmd
	log    string
	exited chan struct{}
}

// spawn starts a process and returns the channel of its first stdout line.
func (b *blueGreen) spawn(name string, env []string, bin string, args ...string) (*child, <-chan string) {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	logPath := filepath.Join(b.dir, fmt.Sprintf("%02d-%s.log", len(b.children), name))
	logFile, err := os.Create(logPath) //nolint:gosec // the test's own log
	b.ok(err)
	cmd := exec.CommandContext(context.Background(), bin, args...) //nolint:gosec // the test's own binaries
	cmd.Env = env
	cmd.Stderr = logFile
	stdout, err := cmd.StdoutPipe()
	b.ok(err)
	b.ok(cmd.Start())
	c := &child{name: name, cmd: cmd, log: logPath, exited: make(chan struct{})}
	first := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(stdout)
		line, _ := reader.ReadString('\n')
		first <- line
		_, _ = io.Copy(logFile, reader)
		_ = cmd.Wait()
		_ = logFile.Close()
		close(c.exited)
	}()
	b.children = append(b.children, c)
	b.t.Cleanup(func() { c.stop(syscall.SIGKILL) })
	return c, first
}

// ports reads the listener line of an engine or the gateway.
func (b *blueGreen) ports(name string, lines <-chan string, timeout time.Duration) (string, string) {
	b.t.Helper()
	select {
	case line := <-lines:
		found := listeners.FindStringSubmatch(line)
		if found == nil {
			b.t.Fatalf("%s listeners: %q", name, line)
		}
		return found[1], found[2]
	case <-time.After(timeout):
		b.t.Fatalf("%s did not report its listeners within %s", name, timeout)
		return "", ""
	}
}

func (c *child) stop(signal syscall.Signal) {
	select {
	case <-c.exited:
		return
	default:
	}
	_ = c.cmd.Process.Signal(signal)
	select {
	case <-c.exited:
	case <-time.After(20 * time.Second):
		_ = c.cmd.Process.Kill()
		<-c.exited
	}
}

func (b *blueGreen) dumpLogs() {
	if !b.t.Failed() {
		return
	}
	for _, c := range b.children {
		data, err := os.ReadFile(c.log)
		if err != nil || len(data) == 0 {
			continue
		}
		if dir := os.Getenv("BG_LOG_DIR"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, filepath.Base(c.log)), data, 0o600) //nolint:gosec // the test's own log copy
		}
		if len(data) > 4000 {
			data = data[len(data)-4000:]
		}
		b.t.Logf("--- %s ---\n%s", filepath.Base(c.log), data)
	}
}

// command returns a run of a one-shot binary, reporting its exit code and output.
func (b *blueGreen) command(bin string, env []string, args ...string) func() (int, string) {
	return func() (int, string) {
		ctx, cancel := context.WithTimeout(b.ctx, 2*time.Minute+b.slack)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // the test's own binaries
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err == nil {
			return 0, string(out)
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), string(out)
		}
		return -1, err.Error()
	}
}

type engineProc struct {
	b              *blueGreen
	name, bin, key string
	state          string
	http, native   string
	process        *child
	generation     int
}

func (e *engineProc) url() string { return "http://" + e.http }

var listeners = regexp.MustCompile(`^http=(127\.0\.0\.1:[0-9]+) native=(127\.0\.0\.1:[0-9]+)\n$`)

const listenerTimeout = 30 * time.Second

func (b *blueGreen) engine(name, bin, key string) *engineProc {
	e := &engineProc{b: b, name: name, bin: bin, key: key, state: filepath.Join(b.dir, "state-"+name)}
	e.start(listenerTimeout)
	return e
}

func (e *engineProc) start(timeout time.Duration) {
	e.b.t.Helper()
	httpAddr, nativeAddr := "127.0.0.1:0", "127.0.0.1:0"
	if e.http != "" {
		httpAddr, nativeAddr = e.http, e.native
	}
	env := append(os.Environ(), "FREEHIRE_ADAPTER_KEY="+e.key, "FREEHIRE_REGISTRY="+e.b.registry())
	process, lines := e.b.spawn("engine-"+e.name, env, e.bin, "--state", e.state, "--http", httpAddr,
		"--listen", nativeAddr, "--keep-snapshots", "2", "--guard-drain")
	e.process = process
	e.http, e.native = e.b.ports("engine "+e.name, lines, timeout)
}

func (e *engineProc) kill() { e.process.stop(syscall.SIGKILL) }

func (e *engineProc) restart() {
	// Only a restart loads a saved catalogue before reporting listeners.
	// Restoring 300k took 53s and 10M took 12 minutes on the rehearsal host.
	e.start(listenerTimeout + time.Duration(e.b.bulk)*250*time.Microsecond)
}

// reset replaces the engine's state, as after losing its volume.
func (e *engineProc) reset() {
	e.generation++
	e.state = filepath.Join(e.b.dir, fmt.Sprintf("state-%s-%d", e.name, e.generation))
	e.start(listenerTimeout)
}

// registry is the skill list of the releases under test.
func (b *blueGreen) registry() string {
	path, err := filepath.Abs(cmp.Or(os.Getenv("FREEHIRE_REGISTRY"), "../../internal/dict/skillvec/registry.go"))
	b.ok(err)
	return path
}

func (b *blueGreen) writeManifest(file string, engines map[string]*engineProc, override map[string]map[string]any) string {
	registry := b.registry()
	migrations, err := filepath.Abs("../../migrations")
	b.ok(err)
	digest := func(path string) string {
		data, err := os.ReadFile(path) //nolint:gosec // the test's own files
		b.ok(err)
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	releases := map[string]map[string]any{}
	for name, e := range engines {
		releases[name] = map[string]any{
			"http": e.url(), "native": e.native, "keyEnv": "BG_KEY_" + strings.ToUpper(name),
			"requires": []string{}, "engine": e.bin, "engineSha256": digest(e.bin),
			"app": b.drainBin, "appSha256": digest(b.drainBin), "registry": registry, "migrations": migrations,
		}
		maps.Copy(releases[name], override[name])
	}
	data, err := json.Marshal(map[string]any{"releases": releases})
	b.ok(err)
	path := filepath.Join(b.dir, file)
	b.ok(os.WriteFile(path, data, 0o600))
	return path
}

// checkIncompatible proves the check refuses, before anything changes, a
// release with an older engine, a destructive migration or a wrong binary.
func (b *blueGreen) checkIncompatible(a, bee *engineProc) {
	b.t.Helper()
	refuse := func(manifest, to, want string) {
		b.t.Helper()
		run := b.command(b.rolloutBin, b.env, "check", "-manifest", manifest, "-from", "a", "-to", to)
		code, out := run()
		if code == 0 || !strings.Contains(out, want) {
			b.t.Fatalf("check must refuse with %q (%d):\n%s", want, code, out)
		}
	}
	if old := os.Getenv("FREEHIRE_PREVIOUS_NATIVE_BIN"); old != "" {
		previous := b.engine("old", old, b.oldKey)
		refuse(b.writeManifest("old.json", map[string]*engineProc{"a": a, "old": previous}, nil), "old", "predates the blue-green protocol")
		previous.process.stop(syscall.SIGTERM)
	}
	dir := filepath.Join(b.dir, "migrations-new")
	b.ok(os.MkdirAll(dir, 0o700))
	names, err := filepath.Glob("../../migrations/*.sql")
	b.ok(err)
	for _, name := range names {
		absolute, err := filepath.Abs(name)
		b.ok(err)
		b.ok(os.Symlink(absolute, filepath.Join(dir, filepath.Base(name))))
	}
	b.ok(os.WriteFile(filepath.Join(dir, "9999_drop.sql"), []byte("ALTER TABLE jobs DROP COLUMN title;\n"), 0o600))
	refuse(b.writeManifest("destructive.json", map[string]*engineProc{"a": a, "b": bee}, map[string]map[string]any{"b": {"migrations": dir}}), "b", "9999_drop.sql")
	refuse(b.writeManifest("tampered.json", map[string]*engineProc{"a": a, "b": bee}, map[string]map[string]any{"b": {"appSha256": strings.Repeat("0", 64)}}), "b", "b app binary")
	refuse(b.writeManifest("feature.json", map[string]*engineProc{"a": a, "b": bee}, map[string]map[string]any{"b": {"requires": []string{"vector_search"}}}), "b", "vector_search")
	if state := b.count("SELECT count(*) FROM searchdb_rollout"); state != 0 {
		b.t.Fatal("check wrote rollout state")
	}
}

func (b *blueGreen) coordinatorArgs(command string, args []string) []string {
	full := []string{command}
	if command == "share" {
		full, args = append(full, args[0]), args[1:]
	}
	full = append(full, "-manifest", b.manifest)
	return append(full, args...)
}

func (b *blueGreen) coordinate(want int, command string, args ...string) string {
	b.t.Helper()
	code, out := b.command(b.rolloutBin, b.env, b.coordinatorArgs(command, args)...)()
	if code != want {
		b.t.Fatalf("search-rollout %s %v exited %d, want %d:\n%s", command, args, code, want, out)
	}
	return out
}

func (b *blueGreen) startCoordinator(command string, args ...string) *child {
	c, _ := b.spawn("coordinator", b.env, b.rolloutBin, b.coordinatorArgs(command, args)...)
	return c
}

func (b *blueGreen) expectRefused(what, want, command string, args ...string) {
	b.t.Helper()
	if out := b.coordinate(1, command, args...); !strings.Contains(out, want) {
		b.t.Fatalf("%s: want %q in:\n%s", what, want, out)
	}
}

// observed waits until the current step's observations pass the test gate.
func (b *blueGreen) observed() {
	b.t.Helper()
	b.eventually(30*time.Second, "enough observations", func() string {
		var raw string
		b.ok(b.pool.QueryRow(b.ctx, "SELECT stats FROM searchdb_rollout").Scan(&raw))
		var stats struct{ Requests, Aligned, Errors, Mismatches int64 }
		b.ok(json.Unmarshal([]byte(raw), &stats))
		if stats.Requests < 3 || stats.Aligned < 3 || stats.Errors != 0 || stats.Mismatches != 0 {
			return raw
		}
		return ""
	})
}

// share raises or lowers the candidate's share once its gate passes.
func (b *blueGreen) share(share int) {
	b.t.Helper()
	b.eventually(30*time.Second, fmt.Sprintf("share %d", share), func() string {
		code, out := b.command(b.rolloutBin, b.env, b.coordinatorArgs("share", gated(strconv.Itoa(share)))...)()
		if code != 0 {
			return out
		}
		return ""
	})
	b.eventually(5*time.Second, "gateway sees the share", func() string {
		var status struct {
			State rollout.State `json:"state"`
		}
		b.gatewayJSON("/rollout", &status)
		if status.State.Share != share {
			return strconv.Itoa(status.State.Share)
		}
		return ""
	})
	var raw []byte
	b.ok(b.pool.QueryRow(b.ctx, "SELECT stats FROM searchdb_rollout").Scan(&raw))
	var stats struct {
		Mismatches int64  `json:"mismatches"`
		Sample     string `json:"sample"`
	}
	b.ok(json.Unmarshal(raw, &stats))
	if stats.Mismatches != 0 {
		b.t.Fatalf("shadow mismatches before share %d: %s", share, stats.Sample)
	}
}

func (b *blueGreen) state() rollout.State {
	b.t.Helper()
	state, err := rollout.Load(b.ctx, b.pool)
	b.ok(err)
	return state
}

func (b *blueGreen) target(release string) rollout.Target {
	b.t.Helper()
	targets, err := rollout.Targets(b.ctx, b.pool)
	b.ok(err)
	return targets[release]
}

func (b *blueGreen) startGateway() {
	env := append(slices.Clone(b.env), "FREEHIRE_SEARCHDB_GATEWAY_KEY="+b.gatewayKey)
	// A restarted gateway takes the same addresses back.
	httpAt, nativeAt := "127.0.0.1:0", "127.0.0.1:0"
	if b.gateway != nil {
		httpAt, nativeAt = strings.TrimPrefix(b.gatewayURL, "http://"), b.nativeAddr
	}
	gateway, lines := b.spawn("gateway", env, b.rolloutBin, "gateway", "-manifest", b.manifest, "-http", httpAt,
		"-native", nativeAt, "-shadow-every", "1", "-max-lag", "5s", "-heartbeat", "4s", "-refresh", "100ms",
		"-attempt-timeout", "2s")
	b.gateway = gateway
	httpAddr, nativeAddr := b.ports("gateway", lines, listenerTimeout)
	b.gatewayURL, b.nativeAddr = "http://"+httpAddr, nativeAddr
}

func (b *blueGreen) producerEnv(release, url, key string) []string {
	return append(slices.Clone(b.env), "FREEHIRE_SEARCHDB_RELEASE="+release, "MEILI_URL="+url, "MEILI_MASTER_KEY="+key)
}

func (b *blueGreen) follow(release string) *child {
	c, _ := b.spawn("drain-"+release, b.producerEnv(release, b.gatewayURL, b.gatewayKey), b.drainBin, "-follow", "-interval", "100ms")
	return c
}

func (b *blueGreen) drainOnce(release, url, key string, args ...string) {
	b.t.Helper()
	if code, out := b.command(b.drainBin, b.producerEnv(release, url, key), args...)(); code != 0 {
		b.t.Fatalf("drain exited %d:\n%s", code, out)
	}
}

func (b *blueGreen) standbyBuild(release string) {
	b.t.Helper()
	env := append(b.producerEnv(release, b.gatewayURL+"/r/"+release, b.gatewayKey), "FREEHIRE_SEARCHDB_STANDBY=1")
	if code, out := b.command(b.reindexBin, env)(); code != 0 || !strings.Contains(out, "reindex done") {
		b.t.Fatalf("standby build exited %d:\n%s", code, out)
	}
}

func (b *blueGreen) rebuildCompanies(url, key string) {
	b.t.Helper()
	b.ok(b.buildCompanies(url, key))
}

// buildCompanies reports how a companies rebuild went; safe off the test's goroutine.
func (b *blueGreen) buildCompanies(url, key string) error {
	client := search.NewClient(url, key)
	rows, err := db.New(b.pool).ListCompaniesForReindex(b.ctx, db.ListCompaniesForReindexParams{BatchSize: 100})
	if err != nil {
		return err
	}
	docs := make([]search.CompanyDocument, len(rows))
	for i, row := range rows {
		docs[i] = search.FromCompany(row)
	}
	r := client.NewCompanyRebuild()
	if err := r.Prepare(b.ctx); err != nil {
		return err
	}
	if err := r.Push(b.ctx, docs); err != nil {
		return err
	}
	return r.Promote(b.ctx)
}

func (b *blueGreen) rebuildSuggestions(url, key string) {
	b.t.Helper()
	r := search.NewClient(url, key).NewSuggestRebuild()
	b.ok(r.Prepare(b.ctx))
	b.ok(r.PushAny(b.ctx, []suggest.Document{{ID: "title-engineer", Text: "Engineer", Kind: "title", Jobs: 30, Searches: 3}}))
	b.ok(r.Promote(b.ctx))
}
