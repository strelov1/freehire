//go:build integration

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/rollout"
)

const readCIJobs = "/indexes/jobs/search"

type readCIRequest struct {
	uri, body string
	header    http.Header
}

type readCIPeer struct {
	*httptest.Server
	calls  atomic.Int32
	last   atomic.Pointer[readCIRequest]
	status atomic.Int32
	result atomic.Value
}

func readCIEngine(t *testing.T, name string) *readCIPeer {
	t.Helper()
	p := &readCIPeer{}
	p.result.Store(`{"hits":[{"id":11},{"id":12}],"totalHits":2}`)
	p.status.Store(http.StatusOK)
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer engine-"+name || r.Header.Get("Cookie") != "" {
			t.Errorf("wrong credentials sent to %s", name)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading request: %v", err)
			return
		}
		p.last.Store(&readCIRequest{uri: r.RequestURI, body: string(body), header: r.Header.Clone()})
		p.calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(int(p.status.Load()))
		if r.URL.Path == "/tasks/7" {
			_, _ = io.WriteString(w, `{"uid":7}`)
			return
		}
		_, _ = io.WriteString(w, p.result.Load().(string))
	}))
	t.Cleanup(p.Close)
	return p
}

type readCIRig struct {
	*gateway
	a, b     *readCIPeer
	manifest rollout.Manifest
}

func readCISetup(t *testing.T) *readCIRig {
	t.Helper()
	a, b := readCIEngine(t, "a"), readCIEngine(t, "b")
	t.Setenv("READ_CI_A", "engine-a")
	t.Setenv("READ_CI_B", "engine-b")
	m := rollout.Manifest{Releases: map[string]rollout.Release{
		"a": {HTTP: a.URL, KeyEnv: "READ_CI_A"},
		"b": {HTTP: b.URL, KeyEnv: "READ_CI_B"},
	}}
	pool := testdb.Pool(t)
	opts := gatewayOptions{maxLag: time.Minute, heartbeat: time.Minute, maxExclude: 2, shadowEvery: 1, refresh: 10 * time.Millisecond, attempt: 2 * time.Second}
	g, err := newGateway(pool, pool, m, "front", opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.client.CloseIdleConnections)
	x := &readCIRig{gateway: g, a: a, b: b, manifest: m}
	x.readCISet(t, `INSERT INTO searchdb_rollout(writer,candidate,epoch,phase,share) VALUES ('a','b',1,'canary',100);
		INSERT INTO searchdb_target(release,capture,built,attested_epoch,heartbeat_at,companies_built_at,suggestions_built_at)
		VALUES ('a',true,true,1,now(),now(),now()),('b',true,true,1,now(),now(),now())`)
	return x
}

func (x *readCIRig) readCISet(t *testing.T, query string) {
	t.Helper()
	if _, err := x.pool.Exec(t.Context(), query); err != nil {
		t.Fatal(err)
	}
	if err := x.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (x *readCIRig) readCIAsk(t *testing.T, path, body string, status int, release string, headers ...string) string {
	t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer front")
	r.Header.Set("Cookie", "caller=1")
	r.Header.Set("Content-Type", "application/json")
	switch len(headers) {
	case 0:
	case 2:
		r.Header.Set(headers[0], headers[1])
	default:
		t.Fatal("want one header override")
	}
	w := httptest.NewRecorder()
	x.handleHTTP(t.Context(), w, r)
	if got := w.Header().Get(rollout.ReleaseHeader); w.Code != status || got != release || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%s %s: got %d from %q, want %d from %q: %s", method, path, w.Code, got, status, release, w.Body)
	}
	return w.Body.String()
}

func TestReadCIHTTP(t *testing.T) {
	x := readCISetup(t)
	x.readCIAsk(t, "/health/", "", 200, "a", "Authorization", "")
	x.readCIAsk(t, readCIJobs, "{}", 403, "", "Authorization", "Bearer engine-a")
	x.readCIAsk(t, "/r/other"+readCIJobs, "{}", 404, "")
	x.readCIAsk(t, readCIJobs, "{}", 400, "", "Content-Encoding", "gzip")
	x.readCIAsk(t, readCIJobs, "{}", 400, "", "Content-Encoding", "unknown")
	var buf bytes.Buffer
	zip := gzip.NewWriter(&buf)
	const request = `{"q":"engineer"}`
	if _, err := io.WriteString(zip, request); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	x.readCIAsk(t, readCIJobs, buf.String()[:buf.Len()-2], 400, "", "Content-Encoding", "gzip")
	if x.a.calls.Load() != 1 || x.b.calls.Load() != 0 {
		t.Fatal("invalid read reached engine")
	}
	got := x.readCIAsk(t, readCIJobs+"?a=b%2Fc", buf.String(), 200, "b", "Content-Encoding", "gzip")
	r := x.b.last.Load()
	if r.body != request || r.uri != readCIJobs+"?a=b%2Fc" || r.header.Get("Content-Encoding") != "" || got != x.b.result.Load() {
		t.Fatalf("bad forwarded request %+v, result %s", r, got)
	}
	x.readCIAsk(t, readCIJobs, "{}", 200, "a", rollout.ReadHeader, "writer")
	x.readCIAsk(t, "/r/b"+readCIJobs, "{}", 200, "b")
	x.readCIAsk(t, "/indexes/jobs/stats", "", 200, "a")
	x.readCISet(t, "UPDATE searchdb_target SET built=false WHERE release='b'")
	x.readCIAsk(t, "/r/b"+readCIJobs, "{}", 404, "")
	x.view.Store(nil)
	x.readCIAsk(t, "/rollout", "", 503, "")
	x.readCIAsk(t, "/health", "", 503, "")
	x.readCIAsk(t, readCIJobs, "{}", 502, "")
}

func TestReadCITaskAfterHandoff(t *testing.T) {
	x := readCISetup(t)
	for _, uid := range []string{"bad", "-1", "2"} {
		x.readCIAsk(t, "/tasks/"+uid, "", 404, "")
	}
	// Submit to B, then roll back to A before asking for the result.
	x.readCISet(t, "UPDATE searchdb_rollout SET writer='b',candidate='a',epoch=2; UPDATE searchdb_target SET attested_epoch=2")
	x.b.result.Store(`{"taskUid":7}`)
	x.b.status.Store(http.StatusAccepted)
	ack := x.readCIAsk(t, "/indexes/jobs/documents", "[]", http.StatusAccepted, "b", rollout.ReleaseHeader, "b")
	uid := 7*rollout.TaskIDSpace + 1
	if ack != fmt.Sprintf(`{"taskUid":%d}`, uid) {
		t.Fatalf("wrong task acknowledgment: %s", ack)
	}
	x.readCISet(t, "UPDATE searchdb_rollout SET writer='a',candidate='b',epoch=3; UPDATE searchdb_target SET attested_epoch=3")
	x.b.status.Store(http.StatusOK)
	path := fmt.Sprintf("/tasks/%d", uid)
	got := x.readCIAsk(t, path, "", 200, "b")
	if got != fmt.Sprintf(`{"uid":%d}`, uid) || x.b.last.Load().uri != "/tasks/7" || x.a.calls.Load() != 0 {
		t.Fatalf("task routed or encoded incorrectly: %s", got)
	}
	x.b.Close()
	x.readCIAsk(t, path, "", 502, "")
	x.readCIAsk(t, "/r/b"+readCIJobs, "{}", 502, "")
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	if x.stats.Errors != 1 {
		t.Fatal("transport failure was not recorded")
	}
}

func TestReadCIExclusions(t *testing.T) {
	x := readCISetup(t)
	status := func(want string, fitness int) {
		t.Helper()
		want += fmt.Sprintf(".%s.%d", x.id, fitness)
		if got := x.readCIAsk(t, "/rollout", "", 200, ""); !strings.Contains(got, `"generation":"`+want+`"`) {
			t.Fatalf("want generation %s: %s", want, got)
		}
	}
	status("1.100.1.0", 1)
	// A cached route must see new exclusions immediately, without a reload.
	_, err := x.pool.Exec(t.Context(), `INSERT INTO searchdb_hidden(job_id,revision) VALUES(93,4);
		INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal) VALUES('b',81,1,1,true)`)
	if err != nil {
		t.Fatal(err)
	}
	status("1.100.1.4", 1)
	x.readCIAsk(t, readCIJobs, `{"filter":"active = true"}`, 200, "b")
	if got := x.b.last.Load().body; !strings.Contains(got, `["active = true","id NOT IN [81,93]"]`) {
		t.Fatalf("candidate filter: %s", got)
	}
	x.readCIAsk(t, readCIJobs, "{}", 200, "a", rollout.ReadHeader, "writer")
	if got := x.a.last.Load().body; got != `{"filter":"id NOT IN [93]"}` {
		t.Fatalf("writer filter: %s", got)
	}
	x.readCIAsk(t, "/r/b"+readCIJobs, `{"filter":3}`, 400, "")
	x.readCIAsk(t, "/indexes/jobs/documents/fetch", `{"ids":[81]}`, 200, "a")
	x.readCIAsk(t, "/indexes/jobs/documents/fetch", `{"ids":[82]}`, 200, "b")
	x.readCISet(t, `INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal)
		VALUES('b',82,2,2,true),('b',83,3,3,true)`)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCISet(t, `UPDATE searchdb_dirty SET removal=false,changed_at=now()-interval '2 minutes'`)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCIAsk(t, "/indexes/companies/search", "{}", 200, "b")
	if x.stats.Fallbacks != 3 {
		t.Fatalf("fallbacks %d", x.stats.Fallbacks)
	}
	x.readCISet(t, `UPDATE searchdb_hidden_total SET revisions=4; DELETE FROM searchdb_hidden`)
	status("1.100.1.4", 2)
	x.readCISet(t, "ALTER TABLE searchdb_hidden RENAME TO hidden_offline")
	x.readCIAsk(t, readCIJobs, "{}", 503, "")
	x.readCIAsk(t, "/r/a"+readCIJobs, "{}", 503, "")
	x.readCIAsk(t, "/rollout", "", 503, "")
	x.readCIAsk(t, "/health", "", 200, "a")
}

func TestReadCIFreshness(t *testing.T) {
	x := readCISetup(t)
	for _, tc := range []struct{ set, index string }{
		{"capture=false", "jobs"},
		{"capture=true,built=false", "jobs"},
		{"built=true,attested_epoch=0", "jobs"},
		{"attested_epoch=1,heartbeat_at=null", "jobs"},
		{"heartbeat_at=now(),error='behind'", "jobs"},
		{"error='',companies_built_at=null", "companies"},
		{"suggestions_built_at=now()-interval '1 hour'", "suggestions"},
	} {
		x.readCISet(t, "UPDATE searchdb_target SET "+tc.set+" WHERE release='b'")
		x.readCIAsk(t, "/indexes/"+tc.index+"/search", "{}", 200, "a")
	}
	x.readCIAsk(t, "/multi-search", `{"queries":[{"indexUid":"jobs"},{"indexUid":"companies"}]}`, 200, "a")
	if x.b.calls.Load() != 0 || x.stats.Fallbacks != 8 {
		t.Fatalf("unfit traffic: %+v", x.stats)
	}
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	x.readCISet(t, `UPDATE searchdb_rollout SET phase='promoting';
		UPDATE searchdb_target SET heartbeat_at=null,error='paused' WHERE release='b'`)
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	staleView := *x.view.Load()
	staleView.at = time.Now().Add(-2 * viewMaxAge)
	x.view.Store(&staleView)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
}

func TestReadCIStandby(t *testing.T) {
	x := readCISetup(t)
	x.readCISet(t, "UPDATE searchdb_rollout SET share=0")
	x.a.status.Store(503)
	x.readCIAsk(t, readCIJobs, "{}", 503, "a")
	x.readCISet(t, "UPDATE searchdb_rollout SET candidate_proven=true,withdrawn=true")
	x.readCIAsk(t, readCIJobs, "{}", 503, "a")
	x.readCISet(t, "UPDATE searchdb_rollout SET withdrawn=false")
	x.a.status.Store(400)
	x.readCIAsk(t, readCIJobs, "{}", 400, "a")
	if x.b.calls.Load() != 0 {
		t.Fatal("unsafe failover")
	}
	// Three failures open the circuit. One request probes the writer before
	// the next skips it entirely.
	before := x.a.calls.Load()
	x.a.status.Store(503)
	for range 5 {
		x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	}
	if x.a.calls.Load()-before != 4 || x.stats.Failovers != 5 {
		t.Fatalf("writer calls %d, failovers %d", x.a.calls.Load(), x.stats.Failovers)
	}
	x.a.status.Store(200)
	x.b.status.Store(503)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	if x.writerFailures.Load() != 0 || x.b.calls.Load() != 6 {
		t.Fatal("writer recovery missed")
	}
}

func TestReadCIWithdraw(t *testing.T) {
	x := readCISetup(t)
	x.a.status.Store(400)
	x.b.status.Store(400)
	x.readCIAsk(t, readCIJobs, "{}", 400, "a")
	if x.stats.Errors != 0 {
		t.Fatal("client error blamed on candidate")
	}
	x.a.status.Store(200)
	x.b.status.Store(503)
	for range 3 {
		x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	}
	v := x.view.Load()
	if !v.state.Withdrawn || v.state.Share != 0 {
		t.Fatalf("candidate still active: %+v", v.state)
	}
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	if x.b.calls.Load() != 4 {
		t.Fatal("withdrawn candidate got a user read")
	}
	again, err := newGateway(x.pool, x.pool, x.manifest, "front", x.options)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !again.view.Load().state.Withdrawn || again.stats.Errors != 3 || !strings.Contains(again.stats.Sample, "503") {
		t.Fatalf("lost withdrawal evidence: %+v", again.stats)
	}
}

func (x *readCIRig) readCICompare(t *testing.T) {
	t.Helper()
	select {
	case sample := <-x.shadows:
		x.shadow(t.Context(), sample)
	default:
		t.Fatal("no shadow sample")
	}
}

func TestReadCIShadow(t *testing.T) {
	x := readCISetup(t)
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	x.readCICompare(t)
	if x.stats.Compared != 1 || x.stats.Aligned != 1 {
		t.Fatalf("missing comparison: %+v", x.stats)
	}
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	x.readCISet(t, "UPDATE searchdb_rollout SET share=0,stepped_at=stepped_at+interval '1 second'")
	x.readCICompare(t)
	if x.a.calls.Load() != 1 || x.stats.Compared != 0 {
		t.Fatal("a previous step affected the new share")
	}
	x.b.result.Store(`{"hits":[{"id":12},{"id":11}],"totalHits":2}`)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCICompare(t)
	if x.stats.OrderOnly != 1 || x.stats.Mismatches != 0 {
		t.Fatalf("order difference: %+v", x.stats)
	}
	x.readCIAsk(t, readCIJobs, `{"sort":["view_count:desc"]}`, 200, "a")
	x.readCICompare(t)
	if x.stats.Compared != 1 {
		t.Fatal("independently refreshed counts were judged")
	}
	x.b.status.Store(503)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCICompare(t)
	if x.stats.Errors != 1 {
		t.Fatal("shadow failure not recorded")
	}
	beforeA, beforeB := x.a.calls.Load(), x.b.calls.Load()
	x.b.status.Store(200)
	x.b.result.Store(`{"hits":[{"id":44}],"totalHits":1}`)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCICompare(t)
	if !x.view.Load().state.Withdrawn || x.stats.Mismatches != 1 || x.b.calls.Load()-beforeB != 2 || x.a.calls.Load()-beforeA != 2 {
		t.Fatalf("mismatch retry: A %d B %d %+v", x.a.calls.Load(), x.b.calls.Load(), x.stats)
	}
}

func TestReadCIWorkerShutdown(t *testing.T) {
	x := readCISetup(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		x.run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	deadline := time.Now().Add(5 * time.Second)
	for {
		x.mu.Lock()
		compared := x.stats.Compared
		x.mu.Unlock()
		if compared == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("shadow worker did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	var stored int
	if err := x.pool.QueryRow(t.Context(), "SELECT (stats->>'compared')::int FROM searchdb_rollout").Scan(&stored); err != nil || stored != 1 {
		t.Fatalf("worker lost observations: %d %v", stored, err)
	}
}

func TestReadCIShadowLag(t *testing.T) {
	x := readCISetup(t)
	x.readCISet(t, `UPDATE searchdb_rollout SET share=0;
		INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal) VALUES('b',12,1,1,true)`)
	x.b.result.Store(`{"hits":[{"id":11}],"totalHits":1}`)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCICompare(t)
	if x.stats.Compared != 1 || x.stats.Mismatches != 0 || x.stats.Aligned != 0 {
		t.Fatalf("pending removal counted as a mismatch or as aligned: %+v", x.stats)
	}
	before := x.b.calls.Load()
	x.readCIAsk(t, "/indexes/jobs/documents/fetch", `{"ids":[12]}`, 200, "a")
	x.readCICompare(t)
	if x.b.calls.Load() != before {
		t.Fatal("shadow fetched a pending removal")
	}
	x.readCISet(t, `INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal)
		VALUES('b',13,2,2,false),('b',14,3,3,false)`)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCICompare(t)
	if x.stats.Compared != 1 || x.stats.Requests != 2 {
		t.Fatalf("unbounded comparison: %+v", x.stats)
	}
	// The first pair may legitimately straddle a change. A fresh pair
	// agrees after both engines catch up.
	x.readCISet(t, "DELETE FROM searchdb_dirty")
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.a.result.Store(x.b.result.Load())
	x.readCICompare(t)
	if x.stats.Compared != 2 || x.stats.Aligned != 1 || x.stats.Mismatches != 0 || x.view.Load().state.Withdrawn {
		t.Fatalf("temporary mismatch persisted: %+v", x.stats)
	}
}

func TestReadCIStatsRetry(t *testing.T) {
	x := readCISetup(t)
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	x.readCICompare(t)
	failed, cancel := context.WithCancel(t.Context())
	cancel()
	x.flush(failed)
	if !x.changed {
		t.Fatal("discarded observations on failed flush")
	}
	x.flush(t.Context())
	var stored int
	if err := x.pool.QueryRow(t.Context(), "SELECT (stats->>'compared')::int FROM searchdb_rollout").Scan(&stored); err != nil || stored != 1 || x.changed {
		t.Fatalf("failed retry: %d %v", stored, err)
	}

	// A late flush must leave the new operator step untouched.
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	x.readCICompare(t)
	if _, err := x.pool.Exec(t.Context(), `UPDATE searchdb_rollout SET share=0, stepped_at=stepped_at+interval '1 second', stats='{}'`); err != nil {
		t.Fatal(err)
	}
	x.flush(t.Context())
	if err := x.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if x.stats.Compared != 0 {
		t.Fatalf("observations leaked into the next step: %+v", x.stats)
	}
}

func TestReadCIStandbyLag(t *testing.T) {
	x := readCISetup(t)
	x.a.status.Store(503)
	x.readCISet(t, `UPDATE searchdb_rollout SET share=0,candidate_proven=true;
		INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal,changed_at)
		VALUES('b',43,1,1,false,now()-interval '1 hour')`)
	x.readCIAsk(t, readCIJobs, "{}", 503, "a")
	x.readCISet(t, "ALTER TABLE searchdb_dirty RENAME TO dirty_offline")
	x.readCIAsk(t, readCIJobs, "{}", 503, "a")
	if x.b.calls.Load() != 0 {
		t.Fatal("standby served without a lag bound")
	}
	x.readCISet(t, "ALTER TABLE dirty_offline RENAME TO searchdb_dirty; DELETE FROM searchdb_dirty")
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
}
