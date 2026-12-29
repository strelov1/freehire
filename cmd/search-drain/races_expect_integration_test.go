//go:build integration

package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

type route struct {
	writer, candidate, phase, note string
	epoch                          int64
	share                          int
}

func (r *rig) route() (out route) {
	r.t.Helper()
	r.ok(r.pool.QueryRow(r.ctx, "SELECT writer, COALESCE(candidate, ''), phase, note, epoch, share FROM searchdb_rollout").
		Scan(&out.writer, &out.candidate, &out.phase, &out.note, &out.epoch, &out.share))
	return out
}

// routed waits until the gateway has read the current routing and step: the same
// route can return after a change in between.
func (r *rig) routed() {
	r.t.Helper()
	r.eventually(10*time.Second, "the gateway sees the route", func() string {
		var status struct {
			State rollout.State `json:"state"`
		}
		r.gatewayJSON("/rollout", &status)
		s := status.State
		seen := route{s.Writer, s.Candidate, s.Phase, s.Note, s.Epoch, s.Share}
		var stepped time.Time
		r.ok(r.pool.QueryRow(r.ctx, "SELECT stepped_at FROM searchdb_rollout").Scan(&stepped))
		if want := r.route(); seen != want || !s.SteppedAt.Equal(stepped) {
			return fmt.Sprintf("%+v at %s, want %+v at %s", seen, s.SteppedAt, want, stepped)
		}
		return ""
	})
}

func (r *rig) generation() string {
	r.t.Helper()
	r.routed()
	var status struct {
		Generation string `json:"generation"`
	}
	r.gatewayJSON("/rollout", &status)
	return status.Generation
}

func (r *rig) read(query string) (release string, status int, ids []int64) {
	r.t.Helper()
	resp, data, err := r.gatewayRequest(http.MethodPost, "/indexes/jobs/search", searchBody(query), nil)
	r.ok(err)
	if resp.StatusCode == http.StatusOK {
		ids, err = hitIDs(data)
		r.ok(err)
	}
	return resp.Header.Get(rollout.ReleaseHeader), resp.StatusCode, ids
}

func (r *rig) readUntilWithdrawn() {
	r.t.Helper()
	r.eventually(20*time.Second, "a comparison withdraws the standby", func() string {
		r.read("Engineer")
		if got := r.route(); got.share != 0 || !strings.HasPrefix(got.note, "withdrawn") {
			return fmt.Sprintf("%+v", got)
		}
		return ""
	})
}

// expectNoAnswer: with the writer down, neither transport may answer from the
// standby; the reads fail instead.
func (r *rig) expectNoAnswer(when string) {
	r.t.Helper()
	for i := range 8 {
		release, status, ids := r.read(fmt.Sprintf("Engineer %d", i%4))
		if status == http.StatusOK {
			r.t.Fatalf("%s, %s answered %v", when, release, ids)
		}
		if reply, err := r.nativeClient().Search(r.ctx, search.SearchParams{Query: "Engineer", Limit: 200}); err == nil {
			r.t.Fatalf("%s, a native read answered %v", when, reply.Hits)
		}
	}
}

// expectInvisible checks every read of the gateway: search, facets and totals,
// multi-search, the native protocol and a fetch by ID.
func (r *rig) expectInvisible(when string, gone ...int64) {
	r.t.Helper()
	shown := len(r.jobs) - len(gone)
	body := fmt.Sprintf(`{"q":"","filter":%q,"limit":100,"facets":["company_slug"]}`, openFilter)
	type results struct {
		Hits []struct {
			ID int64 `json:"id"`
		} `json:"hits"`
		Total  int                       `json:"estimatedTotalHits"`
		Facets map[string]map[string]int `json:"facetDistribution"`
	}
	check := func(path string, found results) {
		r.t.Helper()
		for _, hit := range found.Hits {
			if slices.Contains(gone, hit.ID) {
				r.t.Fatalf("%s: %s shows job %d", when, path, hit.ID)
			}
		}
		if len(found.Hits) != shown || found.Total != shown {
			r.t.Fatalf("%s: %s counts %d hits, total %d, want %d", when, path, len(found.Hits), found.Total, shown)
		}
		want := map[string]int{"co-1": 2, "co-2": 2}
		for _, id := range gone {
			want[[]string{"co-1", "co-1", "co-2", "co-2"}[slices.Index(r.jobs, id)]]--
		}
		if !maps.Equal(found.Facets["company_slug"], want) {
			r.t.Fatalf("%s: %s facets %v, want %v", when, path, found.Facets["company_slug"], want)
		}
	}
	reply := func(path, body string, out any) {
		r.t.Helper()
		resp, data, err := r.gatewayRequest(http.MethodPost, path, body, nil)
		r.ok(err)
		if resp.StatusCode != http.StatusOK {
			r.t.Fatalf("%s: %s returned %d %s", when, path, resp.StatusCode, data)
		}
		r.ok(json.Unmarshal(data, out))
	}
	var single results
	reply("/indexes/jobs/search", body, &single)
	check("search", single)
	var multi struct {
		Results []results `json:"results"`
	}
	reply("/multi-search", fmt.Sprintf(`{"queries":[{"indexUid":"jobs",%s]}`, body[1:]), &multi)
	check("multi-search", multi.Results[0])
	var fetched struct {
		Results []struct {
			ID int64 `json:"id"`
		} `json:"results"`
	}
	ids, err := json.Marshal(gone)
	r.ok(err)
	reply("/indexes/jobs/documents/fetch", fmt.Sprintf(`{"ids":%s,"fields":["id"]}`, ids), &fetched)
	if len(fetched.Results) != 0 {
		r.t.Fatalf("%s: a fetch returned %v", when, fetched.Results)
	}
	for _, id := range r.nativeSearch("Engineer") {
		if slices.Contains(gone, id) {
			r.t.Fatalf("%s: a native read shows job %d", when, id)
		}
	}
	grouped, err := r.nativeClient().DisjunctiveFacetCounts(r.ctx, "Engineer",
		[]search.FacetReq{{Attr: "company_slug"}}, nil)
	r.ok(err)
	if want := (map[string]int64{"co-1": 1, "co-2": 1}); len(gone) == 2 && !maps.Equal(grouped.Facets["company_slug"], want) {
		r.t.Fatalf("%s: native grouped facets %v, want %v", when, grouped.Facets["company_slug"], want)
	}
	if grouped.Total != int64(shown) {
		r.t.Fatalf("%s: native grouped total %d, want %d", when, grouped.Total, shown)
	}
	reply("/indexes/jobs/documents/fetch", `{"limit":100,"fields":["id"]}`, &fetched)
	if len(fetched.Results) != shown {
		r.t.Fatalf("%s: a full fetch returned %v", when, fetched.Results)
	}
	for _, job := range fetched.Results {
		if slices.Contains(gone, job.ID) {
			r.t.Fatalf("%s: a full fetch shows job %d", when, job.ID)
		}
	}
	// Reads that ask for one release leave them out too.
	r.expectHidden(when, "/indexes/jobs/search", map[string]string{rollout.ReadHeader: "writer"}, gone...)
	r.expectHidden(when, "/r/a/indexes/jobs/search", nil, gone...)
}

// expectHidden fails if a search on path shows any of gone.
func (r *rig) expectHidden(when, path string, header map[string]string, gone ...int64) {
	r.t.Helper()
	resp, data, err := r.gatewayRequest(http.MethodPost, path, searchBody(""), header)
	r.ok(err)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("%s: %s %v returned %d %s", when, path, header, resp.StatusCode, data)
	}
	ids, err := hitIDs(data)
	r.ok(err)
	if len(ids) == 0 || slices.ContainsFunc(ids, func(id int64) bool { return slices.Contains(gone, id) }) {
		r.t.Fatalf("%s: %s %v shows %v, hidden: %v", when, path, header, ids, gone)
	}
}

// behindProxy puts a proxy in front of the writer's engine for the gateway and
// the coordinator.
func (r *rig) behindProxy() *engineProxy {
	r.t.Helper()
	return r.behindProxyOf(r.a)
}

// behindProxyOf does the same for either engine.
func (r *rig) behindProxyOf(e *engineProc) *engineProxy {
	r.t.Helper()
	p := r.proxy(e)
	r.manifest = r.writeManifest("proxy.json", map[string]*engineProc{"a": r.a, "b": r.b},
		map[string]map[string]any{e.name: {"http": p.url}})
	r.gateway.stop(syscall.SIGTERM)
	r.startGateway()
	r.routed()
	return p
}

// privatise hides a job the way moderation does.
func (r *rig) privatise(id int64) {
	r.t.Helper()
	r.exec("UPDATE jobs SET is_private=true, updated_at=clock_timestamp() WHERE id=$1", id)
}

// drainQueues runs the writer's drain until both queues are empty.
func (r *rig) drainQueues() {
	r.t.Helper()
	r.eventually(30*time.Second, "the queues are empty", func() string {
		r.drainOnce("a", r.gatewayURL, r.gatewayKey)
		if n := r.count("SELECT (SELECT count(*) FROM search_outbox) + (SELECT count(*) FROM search_delete_outbox)"); n != 0 {
			return fmt.Sprintf("%d queued", n)
		}
		return ""
	})
}

// drainUntilDropped runs the writer's drain until its engine no longer holds id.
func (r *rig) drainUntilDropped(id int64) {
	r.t.Helper()
	r.eventually(30*time.Second, "the writer drops the job", func() string {
		r.drainOnce("a", r.gatewayURL, r.gatewayKey)
		return r.stillListed(r.a, id)
	})
}

// followerDrops stands in for the standby's follower delivering a removal.
func (r *rig) followerDrops(id int64) {
	r.t.Helper()
	token := strconv.FormatUint(rollout.EpochToken(1)|1, 10)
	if status := r.engineWrite(r.b, "/indexes/jobs/documents/delete-batch", fmt.Sprintf("[%d]", id), token); status != http.StatusAccepted {
		r.t.Fatalf("the standby's removal: %d", status)
	}
	r.exec("DELETE FROM searchdb_dirty WHERE target='b' AND job_id=$1", id)
}

// confirmed waits until the gateway has seen every hidden job dropped.
func (r *rig) confirmed() {
	r.t.Helper()
	r.eventually(30*time.Second, "every hidden job is confirmed", func() string {
		if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE NOT applied"); n != 0 {
			return fmt.Sprintf("%d pending", n)
		}
		return ""
	})
}

// settled waits until no write matching where has an unknown outcome. A build
// without write records has none.
func (r *rig) settled(where string) {
	r.t.Helper()
	if r.count("SELECT count(*) FROM pg_tables WHERE tablename='searchdb_writes'") == 0 {
		return
	}
	r.eventually(30*time.Second, "no write is left unsettled", func() string {
		if n := r.count("SELECT count(*) FROM searchdb_writes WHERE " + where); n != 0 {
			return fmt.Sprintf("%d writes", n)
		}
		return ""
	})
}

// expectUnreadable: no path returns jobs.
func (r *rig) expectUnreadable(when string) {
	r.t.Helper()
	multi := fmt.Sprintf(`{"queries":[{"indexUid":"jobs","q":"","filter":%q,"limit":100,"facets":["company_slug"]}]}`, openFilter)
	for _, read := range []struct {
		path, body string
		header     map[string]string
	}{
		{"/indexes/jobs/search", searchBody(""), nil},
		{"/multi-search", multi, nil},
		{"/indexes/jobs/documents/fetch", `{"limit":100}`, nil},
		{"/indexes/jobs/search", searchBody(""), map[string]string{rollout.ReadHeader: "writer"}},
		{"/r/a/indexes/jobs/documents/fetch", `{"limit":100}`, nil},
	} {
		resp, data, err := r.gatewayRequest(http.MethodPost, read.path, read.body, read.header)
		r.ok(err)
		if resp.StatusCode == http.StatusOK {
			r.t.Fatalf("%s: %s %v answered %s", when, read.path, read.header, data)
		}
	}
	client := r.nativeClient()
	if reply, err := client.Search(r.ctx, search.SearchParams{Limit: 200}); err == nil {
		r.t.Fatalf("%s: a native search answered %v", when, reply.Hits)
	}
	if grouped, err := client.DisjunctiveFacetCounts(r.ctx, "", []search.FacetReq{{Attr: "company_slug"}}, nil); err == nil {
		r.t.Fatalf("%s: native grouped facets answered %v", when, grouped.Facets)
	}
}

// attest stands in for a release's follower: a fresh boundary every 50 ms.
func (r *rig) attest(release string, epoch int) (stop func()) {
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			_, err := r.pool.Exec(ctx, `UPDATE searchdb_target SET built=true, attested_epoch=$2,
				boundary_at=clock_timestamp(), heartbeat_at=clock_timestamp()+interval '1 hour', error=''
				WHERE release=$1`, release, epoch)
			if err != nil && ctx.Err() == nil {
				r.t.Error("attest:", err)
				return
			}
			select {
			case <-ctx.Done():
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// hold locks what sql locks until the returned func commits.
func (r *rig) hold(sql string, args ...any) (release func()) {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	r.ok(err)
	r.t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(r.ctx, sql, args...)
	r.ok(err)
	return func() {
		r.t.Helper()
		r.ok(tx.Commit(r.ctx))
	}
}

type outcome struct {
	code int
	out  string
}

// background runs a coordinator command while the case holds it up.
func (r *rig) background(command string, args ...string) <-chan outcome {
	run := r.command(r.rolloutBin, r.env, r.coordinatorArgs(command, args)...)
	done := make(chan outcome, 1)
	go func() {
		code, out := run()
		done <- outcome{code, out}
	}()
	return done
}

// waiting waits until query counts the command blocked at the point the case
// is about to change the world under.
func (r *rig) waiting(done <-chan outcome, what, query string) {
	r.t.Helper()
	r.eventually(30*time.Second, what, func() string {
		select {
		case result := <-done:
			r.t.Fatalf("%s: the command finished first, %d:\n%s", what, result.code, result.out)
		default:
		}
		if r.count(query) == 0 {
			return "not yet"
		}
		return ""
	})
}

func (r *rig) handoffArgs(to string, epoch int) []string {
	return append([]string{"-to", to, "-expected-epoch", strconv.Itoa(epoch), "-timeout", "30s"}, noGate...)
}

// promote hands writes over, standing in for the standby's follower.
func (r *rig) promote(to string, epoch int) {
	r.t.Helper()
	defer r.attest(to, epoch)()
	r.coordinate(0, "promote", r.handoffArgs(to, epoch)...)
}

// reorderedRegistry writes the skill list with its first two names swapped.
func (r *rig) reorderedRegistry() string {
	r.t.Helper()
	data, err := os.ReadFile(r.registry()) //nolint:gosec // the registry the test runs with
	r.ok(err)
	head, list, found := strings.Cut(string(data), "var registry = []string{\n")
	lines := strings.SplitN(list, "\n", 3)
	if !found || len(lines) != 3 {
		r.t.Fatal("unexpected skill registry layout")
	}
	path := filepath.Join(r.dir, "registry.go")
	r.ok(os.WriteFile(path, []byte(head+"var registry = []string{\n"+lines[1]+"\n"+lines[0]+"\n"+lines[2]), 0o600)) //nolint:gosec // the test's own copy
	return path
}
