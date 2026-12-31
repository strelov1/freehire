//go:build integration

package main

import (
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/search/rollout"
)

const (
	writeCIPublish = "/r/b/indexes/jobs_rebuild/publish"
	writeCISwap    = "/r/b/swap-indexes"
	writeCICreate  = "/r/b/indexes"
)

func writeCIPair(index string) string {
	return `[{"indexes":["` + index + `","` + index + `_rebuild"]}]`
}

// capabilities changes what b reports from its nth capabilities call on.
func (r *writeCIRig) capabilities(change func(n int, w http.ResponseWriter, caps rollout.Capabilities) bool) {
	n := 0
	r.b.on(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/capabilities" {
			return false
		}
		n++
		var caps rollout.Capabilities
		r.b.set(func(e *writeCIEngine) { caps = e.caps })
		return change(n, w, caps)
	})
}

func TestWriteCIStandbyBuildIsRecorded(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Preparing, true)

	r.want(r.send("POST", writeCICreate, `{"uid":"jobs_rebuild"}`), 202, "taskUid")
	r.wantTrue("NOT built AND builds = 1 FROM searchdb_target WHERE release='b'")
	if got := r.b.sent("/indexes")[0].header.Get(rollout.FenceHeader); got != writeCIToken(rollout.EpochToken(writeCIEpoch)) {
		t.Fatalf("builder token = %s", got)
	}
	// A follower's token of this epoch is kept.
	supplied := writeCIToken(rollout.EpochToken(writeCIEpoch) | 41)
	const rebuild = "/indexes/jobs_rebuild/documents"
	r.want(r.send("POST", "/r/b"+rebuild, "[]", rollout.FenceHeader, supplied), 202, "taskUid")
	if got := r.b.sent(rebuild)[0].header.Get(rollout.FenceHeader); got != supplied {
		t.Fatalf("follower token = %s, want %s", got, supplied)
	}

	// The record is tried again past a blip: without it the load is repeated.
	r.capabilities(func(n int, w http.ResponseWriter, _ rollout.Capabilities) bool {
		if n != 2 {
			return false
		}
		w.WriteHeader(http.StatusInternalServerError)
		return true
	})
	r.want(r.send("POST", writeCIPublish, "{}"), 202, "taskUid")
	r.wantTrue(`built AND builds = 2 AND state_id = 'state-b' AND state_instance = 'process-b' AND state_tasks = 5
		FROM searchdb_target WHERE release='b'`)

	r.b.on(nil)
	r.want(r.send("POST", writeCISwap, writeCIPair("companies")), 202, "taskUid")
	r.wantTrue("built AND companies_built_at IS NOT NULL FROM searchdb_target WHERE release='b'")

	// Another state holds none of the builds recorded on the old one.
	r.b.set(func(e *writeCIEngine) { e.caps.State.ID = "state-new" })
	r.want(r.send("POST", writeCISwap, writeCIPair("suggestions")), 202, "taskUid")
	r.wantTrue(`NOT built AND companies_built_at IS NULL AND suggestions_built_at IS NOT NULL
		AND state_id = 'state-new' FROM searchdb_target WHERE release='b'`)
}

func TestWriteCIStandbyBuildIsRefusedOrLeftUnrecorded(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Preparing, true)
	unstamped := "NOT built AND suggestions_built_at IS NULL FROM searchdb_target WHERE release='b'"
	suggestions := writeCIPair("suggestions")

	r.capabilities(func(n int, w http.ResponseWriter, caps rollout.Capabilities) bool {
		if n > 1 {
			caps.Instance = "process-restarted"
		}
		writeCIReply(w, http.StatusOK, caps)
		return true
	})
	r.want(r.send("POST", writeCISwap, suggestions), 409, "restarted during the build")

	r.b.fail("/tasks/5", http.StatusOK, `{"status":"failed"}`)
	r.want(r.send("POST", writeCISwap, suggestions), 202, "taskUid")
	r.b.fail("/tasks/5", http.StatusOK, "not json")
	r.want(r.send("POST", writeCISwap, suggestions), 503, "rollout unavailable")
	r.b.fail("/swap-indexes", http.StatusAccepted, "not json")
	r.want(r.send("POST", writeCISwap, suggestions), 503, "rollout unavailable")

	r.b.fail("/capabilities", http.StatusInternalServerError, "down")
	r.want(r.send("POST", writeCICreate, `{"uid":"companies_rebuild"}`), 503, "rollout unavailable")
	r.want(r.send("POST", writeCIPublish, "{}"), 503, "rollout unavailable")
	r.wantTrue(unstamped)

	// A restored copy is refused as the build starts, and loses its recorded builds.
	r.b.on(nil)
	r.exec("UPDATE searchdb_target SET state_id='state-b', state_tasks=99, built=true, builds=4 WHERE release='b'")
	r.want(r.send("POST", writeCICreate, `{"uid":"jobs_rebuild"}`), 409, "restored copy")
	r.wantTrue("NOT built AND builds = 5 AND state_tasks = 99 FROM searchdb_target WHERE release='b'")
	// The same found only as the build ends.
	r.want(r.send("POST", writeCIPublish, "{}"), 409, "restored copy")
	r.wantTrue(unstamped)
}

// The writer's own builds only stamp the collection they replaced.
func TestWriteCIWriterSwapStampsItsCollection(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, false)
	r.want(r.send("POST", "/swap-indexes", writeCIPair("suggestions")), 202, "taskUid")
	r.wantTrue("suggestions_built_at IS NOT NULL AND companies_built_at IS NULL FROM searchdb_target WHERE release='a'")
	r.want(r.send("POST", "/indexes/jobs_rebuild/publish", "{}"), 202, "taskUid")
	r.wantTrue("NOT built AND builds = 0 FROM searchdb_target WHERE release='a'")
}

// A write whose lock connection cannot be had is not forwarded.
func TestWriteCIWithoutAConnectionNothingIsSent(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, false)
	closed, err := pgxpool.NewWithConfig(r.ctx, r.pool.Config())
	r.must(err)
	closed.Close()
	r.g.writes = closed
	r.want(r.send("POST", writeCIDocuments, "[]"), 503, "rollout unavailable")
	if len(r.a.sent("")) != 0 {
		t.Fatal("the write was sent without its lock")
	}
}
