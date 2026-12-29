//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

// noGate lets a share step pass without observations: these cases force their
// state transitions instead of earning them.
var noGate = []string{"-min-requests", "0", "-min-aligned", "0", "-min-dwell", "0s", "-max-latency-ratio", "100", "-max-p99", "30s"}

// TestSearchDBRolloutRaces pins the ways a rollout could show a reader a release
// that never proved itself, lose a change in a handoff, act on a state that moved
// or keep showing a job that stopped being public. Every case runs the real CLI,
// gateway and engines against its own database and stands in for the standby
// follower with SQL, so each interleaving is forced rather than hoped for.
func TestSearchDBRolloutRaces(t *testing.T) {
	raceOwnership(t)
	raceHidden(t)
	raceWrites(t)
	raceRestores(t)
	raceDelayed(t)
}

// Changes of ownership and routing must not act on a state that moved.
func raceOwnership(t *testing.T) {
	t.Helper()
	// The wrong document in the standby must never answer for a dead writer.
	for _, standby := range []struct {
		name  string
		reach func(*rig)
	}{
		{"a standby still preparing does not answer for a dead writer", func(*rig) {}},
		{"a shadow only standby does not answer for a dead writer", func(r *rig) { r.step(0) }},
		{"a withdrawn standby does not answer for a dead writer", func(r *rig) {
			r.step(0, 1)
			r.readUntilWithdrawn()
		}},
	} {
		t.Run(standby.name, func(t *testing.T) {
			r := newRig(t)
			r.poison()
			r.prepare()
			standby.reach(r)
			r.routed()
			r.a.kill()
			r.expectNoAnswer("with the writer down")
			// The gateway learns the same from the database after a restart.
			r.gateway.stop(syscall.SIGTERM)
			r.startGateway()
			time.Sleep(500 * time.Millisecond)
			r.expectNoAnswer("with the writer down, after a gateway restart")
		})
	}

	t.Run("only share 0 lifts a withdrawal", func(t *testing.T) {
		r := newRig(t)
		r.poison()
		r.prepare()
		r.step(0, 1)
		r.readUntilWithdrawn()
		r.expectRefused("a looser share after a withdrawal", "share 0", "share",
			append([]string{"1", "-max-mismatch-rate", "1"}, noGate...)...)
		r.step(0)
		if got := r.route(); got.note != "" {
			t.Fatalf("share 0 left the withdrawal: %+v", got)
		}
	})

	t.Run("a detach between the steps of prepare stops it", func(t *testing.T) {
		r := newRig(t)
		// Commands take the coordinator lock in the order they asked: prepare's
		// first step, the detach, then prepare's second step.
		release := r.hold("SELECT pg_advisory_xact_lock(hashtextextended('freehire/searchdb-coordinator',0))")
		prepared := r.background("prepare", "-candidate", "b")
		r.waiting(prepared, "prepare queues for the coordinator lock", coordinatorWaiters)
		detached := r.background("detach")
		r.eventually(30*time.Second, "the detach queues behind it", func() string {
			if n := r.count(coordinatorWaiters); n != 2 {
				return fmt.Sprintf("%d waiting", n)
			}
			return ""
		})
		release()
		if result := <-detached; result.code != 0 {
			t.Fatalf("detach exited %d:\n%s", result.code, result.out)
		}
		if result := <-prepared; result.code == 0 || !strings.Contains(result.out, "changed concurrently") {
			t.Fatalf("prepare after a detach exited %d:\n%s", result.code, result.out)
		}
		if got := r.route(); got.phase != "idle" || got.candidate != "" {
			t.Fatalf("the refused prepare changed the route: %+v", got)
		}
		if fence := r.fence(r.a); fence != 0 {
			t.Fatalf("the writer stayed fenced at %d after the detach", fence)
		}
		r.coordinate(0, "prepare", "-candidate", "b")
	})

	t.Run("a detach cannot come between prepare's fences and their record", func(t *testing.T) {
		r := newRig(t)
		a := r.proxy(r.a)
		r.manifest = r.writeManifest("proxy.json", map[string]*engineProc{"a": r.a, "b": r.b},
			map[string]map[string]any{"a": {"http": a.url}})
		// The writer's capabilities answer waits here, once the state says the
		// fences are going up and before prepare raises the writer's.
		fencing, proceed := a.hold(func(req *http.Request) bool {
			var fenced bool
			return req.URL.Path == "/capabilities" &&
				r.pool.QueryRow(req.Context(), "SELECT fenced FROM searchdb_rollout").Scan(&fenced) == nil && fenced
		}, false)
		prepared := r.background("prepare", "-candidate", "b")
		fencing()
		detached := r.background("detach")
		var early []outcome
		r.eventually(30*time.Second, "the detach ends or queues", func() string {
			select {
			case result := <-detached:
				early = append(early, result)
				return ""
			default:
			}
			if r.count(coordinatorWaiters) == 0 {
				return "running"
			}
			return ""
		})
		proceed()
		<-prepared
		if len(early) == 0 {
			<-detached
		}
		var recorded bool
		r.ok(r.pool.QueryRow(r.ctx, "SELECT fenced FROM searchdb_rollout").Scan(&recorded))
		if fence := r.fence(r.a); (fence != 0) != recorded {
			t.Fatalf("the writer's fence is %d while the state says fenced=%t", fence, recorded)
		}
	})

	t.Run("rollback refuses a release that never wrote", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.step(0)
		defer r.attest("b", 1)()
		before := r.route()
		r.expectRefused("a rollback to the first candidate", "has not served as writer", "rollback",
			r.handoffArgs("b", 1)...)
		if after := r.route(); after != before {
			t.Fatalf("the refused rollback changed %+v to %+v", before, after)
		}
	})

	t.Run("a release that served as writer stands in and takes over again", func(t *testing.T) {
		r := newRig(t)
		r.canary()
		r.promote("b", 1)
		defer r.attest("a", 2)()
		r.routed()
		r.b.kill()
		r.eventually(15*time.Second, "the proven release answers for the failed writer", func() string {
			if release, status, _ := r.read("Engineer"); status != http.StatusOK || release != "a" {
				return fmt.Sprint(release, " ", status)
			}
			return ""
		})
		// The failed writer stays down: the rollback must not depend on it.
		// Only newer schemas have the column; a withdrawal there stops a rollback.
		if r.count("SELECT count(*) FROM information_schema.columns WHERE table_name='searchdb_rollout' AND column_name='withdrawn'") == 1 {
			r.exec("UPDATE searchdb_rollout SET withdrawn=true, share=0, note='withdrawn: test'")
			r.routed()
			r.expectNoAnswer("with the writer down and the proven release withdrawn")
			r.expectRefused("a rollback to a withdrawn release", "withdrawn", "rollback", r.handoffArgs("a", 2)...)
			r.step(0)
		}
		r.coordinate(0, "rollback", r.handoffArgs("a", 2)...)
		if got := r.route(); got.writer != "a" || got.epoch != 3 {
			t.Fatalf("after the rollback: %+v", got)
		}
	})

	t.Run("a stale share does not undo a withdrawal", func(t *testing.T) {
		r := newRig(t)
		r.poison()
		r.prepare()
		r.step(0, 1)
		// The command reads the state and passes its gate, then waits here.
		release := r.hold("SELECT pg_advisory_xact_lock(hashtextextended('freehire/searchdb-coordinator',0))")
		done := r.background("share", append([]string{"10"}, noGate...)...)
		r.waiting(done, "the share command waits for the coordinator lock", coordinatorWaiters)
		r.readUntilWithdrawn()
		release()
		result := <-done
		if got := r.route(); got.share != 0 || !strings.HasPrefix(got.note, "withdrawn") {
			t.Fatalf("a share decided before the withdrawal took effect: %+v\n%d: %s", got, result.code, result.out)
		}
		if result.code == 0 {
			t.Fatalf("a stale share succeeded:\n%s", result.out)
		}
	})

	t.Run("returning to a share does not revive a cache generation", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.step(0, 1)
		first := r.generation()
		r.step(0, 1)
		if again := r.generation(); again == first {
			t.Fatalf("the same generation %q after leaving and returning to 1%%", again)
		}
	})

	t.Run("promote rechecks whole indexes after waiting for the drain", func(t *testing.T) {
		r := newRig(t)
		r.canary()
		release := r.hold("SELECT pg_advisory_xact_lock(hashtextextended('freehire/searchdb-drain',0))")
		defer r.attest("b", 1)()
		done := r.background("promote", r.handoffArgs("b", 1)...)
		r.waiting(done, "promote waits for the drain lock",
			"SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND query LIKE 'SELECT pg_try_advisory_lock(%'")
		// A companies rebuild of the writer finishes while promote waits.
		r.exec("UPDATE searchdb_target SET companies_built_at=clock_timestamp() WHERE release='a'")
		release()
		result := <-done
		if result.code == 0 || !strings.Contains(result.out, "companies are older") {
			t.Fatalf("promote with stale companies exited %d:\n%s", result.code, result.out)
		}
		if got := r.route(); got.writer != "a" || got.epoch != 1 || got.phase != "canary" {
			t.Fatalf("the refused promote changed the route: %+v", got)
		}
	})

	t.Run("a withdrawal while promote waits for the drain stops it", func(t *testing.T) {
		r := newRig(t)
		r.poison()
		r.canary()
		release := r.hold("SELECT pg_advisory_xact_lock(hashtextextended('freehire/searchdb-drain',0))")
		defer r.attest("b", 1)()
		done := r.background("promote", r.handoffArgs("b", 1)...)
		r.waiting(done, "promote waits for the drain lock",
			"SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND query LIKE 'SELECT pg_try_advisory_lock(%'")
		r.readUntilWithdrawn()
		release()
		if result := <-done; result.code == 0 {
			t.Fatalf("promote of a withdrawn standby succeeded:\n%s", result.out)
		}
		if got := r.route(); got.writer != "a" || got.epoch != 1 || got.share != 0 || !strings.HasPrefix(got.note, "withdrawn") {
			t.Fatalf("the refused promote changed the route: %+v", got)
		}
	})

	t.Run("a handoff keeps changes marked while it requeues", func(t *testing.T) {
		r := newRig(t)
		closed, private, renamed := r.jobs[0], r.jobs[1], r.jobs[2]
		r.canary()
		r.closeJob(closed)
		r.exec("INSERT INTO search_delete_outbox (job_id) VALUES ($1) ON CONFLICT DO NOTHING", closed)
		// The handoff requeues the removal of closed and waits on this row, with
		// its picture of the standby's marks already taken.
		release := r.hold("SELECT 1 FROM search_delete_outbox WHERE job_id=$1 FOR UPDATE", closed)
		defer r.attest("b", 1)()
		done := r.background("promote", r.handoffArgs("b", 1)...)
		r.waiting(done, "the requeue waits for the locked row",
			`SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'
				AND query LIKE '%INSERT INTO search_delete_outbox%'`)
		r.exec("UPDATE jobs SET is_private=true, updated_at=clock_timestamp() WHERE id=$1", private)
		r.exec("UPDATE jobs SET title='Renamed Engineer', updated_at=clock_timestamp() WHERE id=$1", renamed)
		r.exec("SELECT searchdb_mark(ARRAY[$1]::bigint[], false)", renamed)
		release()
		if result := <-done; result.code != 0 {
			t.Fatalf("promote exited %d:\n%s", result.code, result.out)
		}
		var lost []string
		for _, change := range []struct {
			what string
			id   int64
		}{{"the privatisation", private}, {"the rename", renamed}} {
			if r.count(`SELECT (SELECT count(*) FROM searchdb_dirty WHERE target='b' AND job_id=$1)
				+ (SELECT count(*) FROM search_outbox WHERE job_id=$1)
				+ (SELECT count(*) FROM search_delete_outbox WHERE job_id=$1)`, change.id) == 0 {
				lost = append(lost, fmt.Sprintf("%s of job %d", change.what, change.id))
			}
		}
		if len(lost) != 0 {
			t.Fatalf("in no mark and no queue: %s", strings.Join(lost, ", "))
		}
		// The new writer's drain delivers them, marks and all.
		r.routed()
		r.drainOnce("b", r.gatewayURL, r.gatewayKey)
		r.eventually(10*time.Second, "the new writer applies the kept changes", func() string { return r.listingDiff(r.b) })
		if n := r.count("SELECT count(*) FROM searchdb_dirty WHERE target='b'"); n != 0 {
			t.Fatalf("the writer keeps %d marks after draining", n)
		}
	})
}
