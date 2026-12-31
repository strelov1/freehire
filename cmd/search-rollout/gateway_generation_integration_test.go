//go:build integration

package main

import (
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/search/rollout"
)

func (x *readCIRig) generation(t *testing.T, fit bool) string {
	t.Helper()
	var status struct {
		Generation string            `json:"generation"`
		Unfit      map[string]string `json:"unfit"`
	}
	body := x.readCIAsk(t, "/rollout", "", 200, "")
	if err := json.Unmarshal([]byte(body), &status); err != nil {
		t.Fatal(err)
	}
	if status.Generation == "" || (status.Unfit["jobs"] == "") != fit {
		t.Fatalf("want jobs fitness %t, got %+v", fit, status)
	}
	return status.Generation
}

func TestGatewayGenerationTracksHeartbeatExpiryAndRecovery(t *testing.T) {
	x := readCISetup(t)
	const refresh = "UPDATE searchdb_target SET heartbeat_at=clock_timestamp() WHERE release='b'"
	first := x.generation(t, true)
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	x.readCISet(t, refresh)
	if got := x.generation(t, true); got != first {
		t.Fatalf("ordinary heartbeat changed generation from %s to %s", first, got)
	}

	// Age the heartbeat in the serving view, before the next poll.
	expire := func() {
		v := x.view.Load()
		target := v.targets["b"]
		past := time.Now().Add(-2 * x.options.heartbeat)
		target.HeartbeatAt = &past
		v.targets["b"] = target
	}
	expire()
	fallback := x.generation(t, false)
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCISet(t, "UPDATE searchdb_target SET heartbeat_at=now()-interval '2 minutes' WHERE release='b'")
	if fallback == first || x.generation(t, false) != fallback {
		t.Fatalf("expected one new generation for fallback, got %s then %s", first, fallback)
	}
	x.readCISet(t, refresh)
	recovered := x.generation(t, true)
	x.readCIAsk(t, readCIJobs, "{}", 200, "b")
	if recovered == first || recovered == fallback {
		t.Fatalf("recovery reused generation %s", recovered)
	}

	// A direct read fell back, but nobody asked for the generation until recovery.
	expire()
	x.readCIAsk(t, readCIJobs, "{}", 200, "a")
	x.readCISet(t, refresh)
	if got := x.generation(t, true); got == recovered {
		t.Fatalf("missed expiry between status requests: %s", got)
	}
}

func TestGatewayGenerationTracksQueueLimits(t *testing.T) {
	for _, tc := range []struct{ name, exceed string }{
		{"lag", "UPDATE searchdb_dirty SET changed_at=now()-interval '2 minutes' WHERE job_id=1"},
		{"removals", "INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal) VALUES('b',3,3,3,true)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := readCISetup(t)
			first := x.generation(t, true)
			x.readCISet(t, `INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal)
				VALUES ('b',1,1,1,true),('b',2,2,2,true)`)
			if got := x.generation(t, true); got != first {
				t.Fatal("removals at the limit changed the generation")
			}
			if _, err := x.pool.Exec(t.Context(), tc.exceed); err != nil {
				t.Fatal(err)
			}
			// The cache check itself must detect fallback, before a read or poll.
			fallback := x.generation(t, false)
			x.readCIAsk(t, readCIJobs, "{}", 200, "a")
			x.readCISet(t, "UPDATE searchdb_target SET heartbeat_at=clock_timestamp() WHERE release='b'")
			if fallback == first || x.generation(t, false) != fallback {
				t.Fatal("fallback must change the generation exactly once")
			}
			x.readCISet(t, "DELETE FROM searchdb_dirty")
			recovered := x.generation(t, true)
			x.readCIAsk(t, readCIJobs, "{}", 200, "b")
			if recovered == first || recovered == fallback || x.generation(t, true) != recovered {
				t.Fatal("expected a new, stable generation on recovery")
			}
			// Only a direct read saw this fallback before the queue recovered.
			x.readCISet(t, `INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal)
				VALUES ('b',1,1,1,true),('b',2,2,2,true); `+tc.exceed)
			x.readCIAsk(t, readCIJobs, "{}", 200, "a")
			x.readCISet(t, "DELETE FROM searchdb_dirty")
			if x.generation(t, true) == recovered {
				t.Fatal("missed a fallback between status requests")
			}
		})
	}
}

func TestGatewayGenerationSkipsNonservingQueues(t *testing.T) {
	x := readCISetup(t)
	x.readCISet(t, "UPDATE searchdb_rollout SET share=0; ALTER TABLE searchdb_dirty RENAME TO dirty_offline")
	x.generation(t, true)
	x.readCISet(t, "UPDATE searchdb_rollout SET candidate_proven=true")
	x.readCIAsk(t, "/rollout", "", 503, "")
	x.readCISet(t, "UPDATE searchdb_rollout SET phase='idle', candidate=null")
	x.generation(t, false)
}

func TestGatewayGenerationRechecksCandidateAfterHandoff(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Canary, true)
	r.g.options.heartbeat = time.Minute
	r.g.options.maxLag = time.Minute
	r.exec("UPDATE searchdb_rollout SET share=100")
	r.exec("UPDATE searchdb_target SET built=true,attested_epoch=$1,heartbeat_at=now()", writeCIEpoch)
	r.exec("INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal) VALUES('b',1,1,1,true)")
	r.must(r.g.reload(r.ctx))
	var got *view
	var jobs string
	release := r.blockGateway("LOCK TABLE searchdb_hidden IN ACCESS EXCLUSIVE MODE", func() {
		got, _, jobs = r.g.cacheGeneration(r.ctx)
	})
	r.exec("UPDATE searchdb_rollout SET writer='b',candidate='a'")
	r.must(r.g.reload(r.ctx))
	release()
	if got == nil || got.state.Candidate != "a" || jobs != "" {
		t.Fatalf("old queue affected the new candidate: view %+v, unfit %q", got, jobs)
	}
}
