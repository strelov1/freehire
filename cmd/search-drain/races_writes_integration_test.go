//go:build integration

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// holding runs sql in a transaction left open until commit. blocked returns once
// the gateway's record of a write sent meanwhile waits for that transaction, and
// fails if the write is answered first.
func (r *rig) holding(sql string, args ...any) (blocked func(wrote <-chan int), commit func()) {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	r.ok(err)
	r.t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	var holder int32
	r.ok(tx.QueryRow(r.ctx, "SELECT pg_backend_pid()").Scan(&holder))
	_, err = tx.Exec(r.ctx, sql, args...)
	r.ok(err)
	blocked = func(wrote <-chan int) {
		r.t.Helper()
		r.eventually(5*time.Second, "the write waits for the open transaction", func() string {
			select {
			case status := <-wrote:
				r.t.Fatalf("the write was answered %d before the transaction committed", status)
			default:
			}
			if r.count(`SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
				AND query LIKE '%INSERT INTO searchdb_writes%'`, holder) == 0 {
				return "not blocked yet"
			}
			return ""
		})
	}
	return blocked, func() {
		r.t.Helper()
		r.ok(tx.Commit(r.ctx))
	}
}

// Writes with an unknown or late outcome, and releases that differ.
func raceWrites(t *testing.T) {
	t.Helper()
	// A network can deliver a write after its sender stopped waiting: the gateway
	// died, or the connection broke. The job it carries must not come back.
	for _, outlived := range []struct {
		name          string
		beforeRestart bool
	}{
		{"delivered after the restarted gateway fenced it off", false},
		{"delivered while the gateway was down", true},
	} {
		t.Run("a write that outlives its gateway, "+outlived.name, func(t *testing.T) {
			r := newRig(t)
			a := r.behindProxy()
			r.prepare()
			r.step(0)
			private := r.jobs[0]
			open := r.document(private)
			arrived, _, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"))
			wrote := r.write(open)
			arrived()
			r.gateway.stop(syscall.SIGKILL)
			if status := <-wrote; status != 0 {
				t.Fatalf("a killed gateway answered %d", status)
			}
			r.privatise(private)
			status := 0
			if outlived.beforeRestart {
				if status = deliver(); status != http.StatusAccepted {
					t.Fatalf("the engine took the write with %d", status)
				}
			}
			r.startGateway()
			r.routed()
			r.expectInvisible("after the restart", private)
			r.settled("true")
			r.drainUntilDropped(private)
			r.followerDrops(private)
			r.confirmed()
			if !outlived.beforeRestart {
				status = deliver()
			}
			r.expectInvisible("after the delayed write", private)
			if held := r.stillListed(r.a, private); held != "" {
				t.Fatalf("the writer holds job %d again after the write answered %d", private, status)
			}
			if !outlived.beforeRestart && status != http.StatusConflict {
				t.Fatalf("the engine took a fenced off write with %d", status)
			}
			// Writes go on under the new token.
			if status := <-r.write(r.document(r.jobs[1])); status != http.StatusAccepted {
				t.Fatalf("a write after the barrier: %d", status)
			}
		})
	}

	for name, givenUp := range map[string]bool{"": false, ", over a removal the drain gave up on": true} {
		t.Run("a write applied late is reconciled with PostgreSQL"+name, func(t *testing.T) {
			r := newRig(t)
			a := r.behindProxy()
			r.prepare()
			r.step(0)
			closed := r.jobs[0]
			open := r.document(closed)
			arrived, _, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"))
			wrote := r.write(open)
			arrived()
			r.closeJob(closed)
			r.drainUntilDropped(closed)
			r.gateway.stop(syscall.SIGKILL)
			<-wrote
			// The open document lands after the closure left the engine.
			if status := deliver(); status != http.StatusAccepted {
				t.Fatalf("the engine took the write with %d", status)
			}
			if r.stillListed(r.a, closed) == "" {
				t.Fatal("the engine does not list the closed job, so this proves nothing")
			}
			if givenUp {
				r.exec(`INSERT INTO search_delete_outbox (job_id, failed_at, attempts) VALUES ($1, clock_timestamp(), 100)`, closed)
			}
			r.startGateway()
			r.routed()
			r.settled("true")
			// The drain's audit walks the index slowly; the barrier asks at once.
			r.eventually(5*time.Second, "the removal is queued again", func() string {
				if r.count("SELECT count(*) FROM search_delete_outbox WHERE job_id=$1 AND failed_at IS NULL", closed) != 1 {
					return "not queued"
				}
				return ""
			})
			r.drainUntilDropped(closed)
		})
	}

	for _, unknown := range []struct {
		name    string
		instead []int
	}{
		{"a write whose answer is lost is fenced off", nil},
		{"a write a proxy gave up on is fenced off", []int{http.StatusGatewayTimeout}},
	} {
		t.Run(unknown.name, func(t *testing.T) {
			r := newRig(t)
			a := r.behindProxy()
			r.prepare()
			r.step(0)
			private := r.jobs[0]
			open := r.document(private)
			arrived, lose, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"), unknown.instead...)
			wrote := r.write(open)
			arrived()
			r.privatise(private)
			lose()
			want := http.StatusBadGateway
			if len(unknown.instead) > 0 {
				want = unknown.instead[0]
			}
			if status := <-wrote; status != want {
				t.Fatalf("a write of unknown outcome: %d", status)
			}
			r.settled("true")
			r.drainUntilDropped(private)
			r.followerDrops(private)
			r.confirmed()
			if status := deliver(); status != http.StatusConflict {
				t.Fatalf("the engine took a fenced off write with %d", status)
			}
			r.expectInvisible("after the delayed write", private)
			if held := r.stillListed(r.a, private); held != "" {
				t.Fatalf("the writer holds job %d again", private)
			}
		})
	}

	t.Run("a write a barrier refused is sent again", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		r.prepare()
		r.step(0)
		arrived, release := a.hold(request(http.MethodPost, "/indexes/jobs/documents"), false)
		wrote := r.write(r.document(r.jobs[1]))
		arrived()
		// Another gateway's write left behind: fencing it off raises the writer's token.
		r.exec(`INSERT INTO searchdb_writes (gateway, n, release, token, job_ids)
			SELECT 'gone', 1, writer, (epoch << 32) + write_generation, '{}' FROM searchdb_rollout`)
		r.settled("gateway = 'gone'")
		release()
		if status := <-wrote; status != http.StatusAccepted {
			t.Fatalf("the write refused by the barrier: %d", status)
		}
		if n := r.count("SELECT write_generation FROM searchdb_rollout"); n != 2 {
			t.Fatalf("write generation %d after one barrier", n)
		}
		r.settled("true")
	})

	t.Run("a lost write of an unfenced writer keeps its job hidden until prepare", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		private := r.jobs[0]
		open := r.document(private)
		arrived, lose, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"))
		wrote := r.write(open)
		arrived()
		r.privatise(private)
		lose()
		<-wrote
		r.drainUntilDropped(private)
		r.confirmationRound("")
		if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE job_id=$1 AND NOT applied", private); n != 1 {
			t.Fatal("confirmed while the write can still arrive")
		}
		if status := deliver(); status != http.StatusAccepted {
			t.Fatalf("the unfenced write: %d", status)
		}
		r.expectInvisible("after the delayed write", private)
		r.expectRefused("a detach meanwhile", "rerun", "detach")
		r.prepare()
		r.settled("true")
		r.drainUntilDropped(private)
		r.followerDrops(private)
		r.confirmed()
		r.expectInvisible("after the fence", private)
	})

	// Closing marked the document and left nothing queued, so the deletion marks
	// nothing of its own: the write has to be undone as soon as it is answered.
	t.Run("a write answered after its job closed does not outlive its deletion", func(t *testing.T) {
		r := newRig(t)
		closed := r.jobs[0]
		open := r.document(closed)
		r.closeJob(closed)
		r.drainQueues()
		if status := <-r.write(open); status != http.StatusAccepted {
			t.Fatalf("the old write: %d", status)
		}
		r.exec("DELETE FROM jobs WHERE id=$1", closed)
		r.expectInvisible("once deleted", closed)
		r.drainUntilDropped(closed)
		r.confirmed()
		r.expectInvisible("once removed", closed)
	})

	// An uncommitted deletion looks like nothing happened: the write has to wait
	// it out, or neither sees the other.
	t.Run("a write made while a closed job is being deleted is hidden", func(t *testing.T) {
		r := newRig(t)
		closed := r.jobs[0]
		open := r.document(closed)
		r.closeJob(closed)
		r.drainQueues()
		blocked, commit := r.holding("DELETE FROM jobs WHERE id=$1", closed)
		wrote := r.write(open)
		blocked(wrote)
		commit()
		if status := <-wrote; status != http.StatusAccepted {
			t.Fatalf("the old write: %d", status)
		}
		r.expectInvisible("once deleted", closed)
		r.drainUntilDropped(closed)
		r.confirmed()
	})

	// The write waits for the row the change holds, and then hides a public job.
	t.Run("a write that waited for a job to turn public does not keep it hidden", func(t *testing.T) {
		r := newRig(t)
		job := r.jobs[0]
		document := r.document(job)
		r.privatise(job)
		r.drainUntilDropped(job)
		r.confirmed()
		blocked, commit := r.holding("UPDATE jobs SET is_private=false, updated_at=clock_timestamp() WHERE id=$1", job)
		wrote := r.write(document)
		blocked(wrote)
		commit()
		if status := <-wrote; status != http.StatusAccepted {
			t.Fatalf("the write: %d", status)
		}
		r.eventually(5*time.Second, "the public job shows again", func() string {
			resp, data, err := r.gatewayRequest(http.MethodPost, "/indexes/jobs/search", searchBody(""), nil)
			r.ok(err)
			ids, err := hitIDs(data)
			r.ok(err)
			if !slices.Contains(ids, job) {
				return fmt.Sprintf("%d %v", resp.StatusCode, ids)
			}
			return ""
		})
	})

	t.Run("a write of a single document is recorded", func(t *testing.T) {
		r := newRig(t)
		private := r.jobs[0]
		one := strings.TrimSuffix(strings.TrimPrefix(r.document(private), "["), "]")
		r.privatise(private)
		r.drainUntilDropped(private)
		r.confirmed()
		if status := <-r.write(one); status != http.StatusAccepted {
			t.Fatalf("a late write: %d", status)
		}
		r.expectInvisible("after the late write", private)
	})

	t.Run("a lost write before prepare does not stop detach", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		arrived, lose, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"))
		wrote := r.write(r.document(r.jobs[1]))
		arrived()
		lose()
		<-wrote
		deliver()
		r.coordinate(0, "detach")
	})

	t.Run("nothing held back during a rollout fences the writer again after detach", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		r.prepare()
		r.coordinate(0, "finish", "-expected-epoch", "1")
		document := r.document(r.jobs[0])
		written := func(when string) {
			t.Helper()
			if status := <-r.write(document); status != http.StatusAccepted {
				t.Fatalf("%s: a write through the gateway: %d", when, status)
			}
		}
		unfenced := func(when string) {
			t.Helper()
			if status := r.engineWrite(r.a, "/indexes/jobs/documents", `[]`, ""); status != http.StatusAccepted || r.fence(r.a) != 0 {
				t.Fatalf("%s: an unfenced write: %d, fence %d", when, status, r.fence(r.a))
			}
		}
		arrived, lose, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"), http.StatusBadGateway)
		wrote := r.write(document)
		arrived()
		lose()
		<-wrote
		// The gateway fences it off and the drain writes its job again.
		r.settled("true")
		r.drainQueues()
		r.confirmed()
		r.coordinate(0, "detach")
		if status := deliver(); status != http.StatusConflict {
			t.Fatalf("the write held back past detach: %d", status)
		}
		fencing := fmt.Sprintf(`{"token":%d}`, rollout.WriterToken(1, 2))
		if status := r.engineWrite(r.a, "/fence", fencing, ""); status != http.StatusConflict {
			t.Fatalf("a fence request from before detach: %d", status)
		}
		unfenced("after detach")

		// The next rollout takes a newer epoch and can be detached again.
		r.coordinate(0, "prepare", "-candidate", "b")
		written("in the next rollout")
		r.coordinate(0, "finish", "-expected-epoch", "2")

		// The engine lifts the fence and detach loses the answer: the gateway
		// writes on in the newer epoch.
		arrived, lose, deliver = a.delay(request(http.MethodDelete, "/fence"), http.StatusBadGateway)
		detaching := r.background("detach")
		arrived()
		lose()
		if got := <-detaching; got.code == 0 || !strings.Contains(got.out, "rerun detach") {
			t.Fatalf("detach without an answer: %d %s", got.code, got.out)
		}
		if status := deliver(); status != http.StatusOK {
			t.Fatalf("the lift: %d", status)
		}
		written("after the lift that detach did not hear of")

		// A lift that arrives after a newer write leaves its fence alone.
		arrived, lose, deliver = a.delay(request(http.MethodDelete, "/fence"), http.StatusBadGateway)
		detaching = r.background("detach")
		arrived()
		lose()
		<-detaching
		written("before the late lift")
		if status := deliver(); status != http.StatusConflict || r.fence(r.a) == 0 {
			t.Fatalf("a late lift: %d, fence %d", status, r.fence(r.a))
		}
		r.confirmed()
		r.coordinate(0, "detach")
		unfenced("after detach ran again")
		if epoch := r.route().epoch; epoch != 5 {
			t.Fatalf("epoch %d", epoch)
		}
		// A rollout state from before a detach, as a restored one would be.
		r.exec("UPDATE searchdb_rollout SET epoch=2")
		r.expectRefused("prepare from before a detach", "since a detach", "prepare", "-candidate", "b")
		unfenced("after the refused prepare")
		r.exec("UPDATE searchdb_rollout SET detached=false")
		if status := <-r.write(document); status != http.StatusConflict {
			t.Fatalf("a write stamped with an epoch from before a detach: %d", status)
		}
		r.coordinate(0, "init", "-writer", "a")
		written("after init moved the old state on")
	})

	// A wave of the drain names tens of thousands of jobs, and recording it has
	// to fit in the time the gateway gives that.
	t.Run("a write of a large batch is recorded in time", func(t *testing.T) {
		r := newRig(t)
		rows, err := r.pool.Query(r.ctx, `INSERT INTO jobs (source, external_id, url, title, company, company_slug,
				description, public_slug, content_hash, role_fingerprint, cities, enrichment, category)
			SELECT 'test', 'bulk-'||g, 'http://example.test', 'Bulk', 'Acme', 'co-1', 'x', 'job-bulk-'||g, 'h-bulk-'||g,
				'fp-bulk-'||g, '{}', '{}', 'backend' FROM generate_series(1, 40000) g RETURNING id`)
		r.ok(err)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		r.ok(err)
		documents := make([]string, len(ids))
		for i, id := range ids {
			documents[i] = fmt.Sprintf(`{"id":%d,"title":"Bulk","company_slug":"co-1"}`, id)
		}
		if status := <-r.write("[" + strings.Join(documents, ",") + "]"); status != http.StatusAccepted {
			t.Fatalf("a wave of %d documents: %d", len(ids), status)
		}
		r.settled("true")
		if n := r.count("SELECT count(*) FROM searchdb_hidden"); n != 0 {
			t.Fatalf("%d open jobs hidden", n)
		}
	})

	// One release that does not answer holds up only its own lost writes.
	t.Run("a hung standby does not hold up the writer's lost writes", func(t *testing.T) {
		r := newRig(t)
		b := r.behindProxyOf(r.b)
		r.prepare()
		r.step(0)
		arrived, _ := b.hold(request(http.MethodGet, "/capabilities"), false)
		r.exec(`INSERT INTO searchdb_writes (gateway, n, release, token, job_ids) VALUES ('gone', 1, 'b', 1, '{}')`)
		arrived()
		r.exec(`INSERT INTO searchdb_writes (gateway, n, release, token, job_ids)
			SELECT 'gone', 2, writer, (epoch << 32) + write_generation, '{}' FROM searchdb_rollout`)
		r.eventually(5*time.Second, "the writer's lost write is fenced off", func() string {
			if n := r.count("SELECT count(*) FROM searchdb_writes WHERE release='a'"); n != 0 {
				return fmt.Sprintf("%d left", n)
			}
			return ""
		})
	})

	// A rebuild index can still hold a job that left the live one: its reads, or
	// a swap, would show it again.
	t.Run("a job a rebuild still holds stays hidden", func(t *testing.T) {
		r := newRig(t)
		private := r.jobs[0]
		r.engineCall(r.a, "/indexes", `{"uid":"jobs_rebuild","primaryKey":"id"}`)
		r.engineCall(r.a, "/indexes/jobs_rebuild/documents", r.document(private))
		r.engineCall(r.a, "/indexes/jobs_rebuild/documents", r.document(r.jobs[1]))
		r.privatise(private)
		r.drainUntilDropped(private)
		r.confirmationRound("")
		if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE job_id=$1 AND NOT applied", private); n != 1 {
			t.Fatal("confirmed while a rebuild index holds it")
		}
		r.expectHidden("in the rebuild index", "/indexes/jobs_rebuild/search", nil, private)
		r.engineDo(http.MethodDelete, r.a, "/indexes/jobs_rebuild", "")
		r.confirmed()
	})

	t.Run("a standby answers no jobs reads before it is built", func(t *testing.T) {
		r := newRig(t)
		r.coordinate(0, "prepare", "-candidate", "b")
		r.routed()
		resp, data, err := r.gatewayRequest(http.MethodPost, "/r/b/indexes/jobs/search", searchBody(""), nil)
		r.ok(err)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("a standby not built yet answered %d %s", resp.StatusCode, data)
		}
	})

	// Before a prepare nothing fences writes off, so an answered one whose record
	// could not be dropped has to be settled again.
	t.Run("an answered write that could not be settled is settled later", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		closed := r.jobs[0]
		open := r.document(closed)
		r.closeJob(closed)
		r.drainQueues()
		arrived, release := a.hold(request(http.MethodPost, "/indexes/jobs/documents"), true)
		wrote := r.write(open)
		arrived()
		commit := r.hold("DELETE FROM jobs WHERE id=$1", closed)
		release()
		if status := <-wrote; status != http.StatusAccepted {
			t.Fatalf("the write: %d", status)
		}
		if n := r.count("SELECT count(*) FROM searchdb_writes"); n != 1 {
			t.Fatalf("settled under an uncommitted deletion: %d records left", n)
		}
		commit()
		r.settled("true")
		r.expectInvisible("once deleted", closed)
	})

	t.Run("a removal the drain gave up on is retried", func(t *testing.T) {
		r := newRig(t)
		private := r.jobs[0]
		r.exec("UPDATE jobs SET is_private=true, updated_at=clock_timestamp() WHERE id=$1", private)
		r.exec("UPDATE search_delete_outbox SET failed_at=clock_timestamp(), attempts=100 WHERE job_id=$1", private)
		r.eventually(10*time.Second, "the removal is queued again", func() string {
			if r.count("SELECT count(*) FROM search_delete_outbox WHERE job_id=$1 AND failed_at IS NULL", private) != 1 {
				return "still given up"
			}
			return ""
		})
		r.drainOnce("a", r.gatewayURL, r.gatewayKey)
		r.eventually(10*time.Second, "the gateway confirms it", func() string {
			if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE NOT applied"); n != 0 {
				return fmt.Sprintf("%d pending", n)
			}
			return ""
		})
		r.coordinate(0, "detach")
	})

	t.Run("a rerun rollback of a withdrawn release resumes writes", func(t *testing.T) {
		r := newRig(t)
		r.canary()
		r.promote("b", 1)
		defer r.attest("a", 2)()
		// A rollback interrupted after it paused writes, and A withdrawn since.
		r.exec("UPDATE searchdb_rollout SET phase='promoting', interrupt=true, withdrawn=true, note='withdrawn: test'")
		r.expectRefused("a rerun of the rollback", "share 0", "rollback", r.handoffArgs("a", 2)...)
		if got := r.route(); got.writer != "b" || got.phase != "canary" || got.epoch != 3 {
			t.Fatalf("writes stay paused: %+v", got)
		}
		r.step(0)
	})

	t.Run("an abort right after the pause does not fence the writer out", func(t *testing.T) {
		r := newRig(t)
		r.canary()
		// The pause and an abort of it, both before promote reads the state back.
		r.exec(`CREATE FUNCTION abort_at_once() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
			UPDATE searchdb_rollout SET phase='canary', epoch=epoch+1, share=0, interrupt=false;
			RETURN NULL; END $$`)
		r.exec(`CREATE TRIGGER abort_at_once AFTER UPDATE ON searchdb_rollout FOR EACH ROW
			WHEN (OLD.phase='canary' AND NEW.phase='promoting') EXECUTE FUNCTION abort_at_once()`)
		r.expectRefused("a promote aborted as it paused", "aborted meanwhile", "promote", r.handoffArgs("b", 1)...)
		if fence := r.fence(r.a); fence >= rollout.EpochToken(3) {
			t.Fatalf("the writer is fenced at %d, past the epoch it writes in", fence)
		}
	})

	t.Run("releases with different skill lists are not paired", func(t *testing.T) {
		r := newRig(t)
		reordered := r.reorderedRegistry()
		original := os.Getenv("FREEHIRE_REGISTRY")
		t.Setenv("FREEHIRE_REGISTRY", reordered)
		c := r.engine("c", os.Getenv("FREEHIRE_NATIVE_BIN"), r.cKey)
		t.Setenv("FREEHIRE_REGISTRY", original)
		engines := map[string]*engineProc{"a": r.a, "b": r.b, "c": c}
		// Each engine matches its own release's list, so only comparing the two
		// releases can see the difference.
		r.manifest = r.writeManifest("registry.json", engines, map[string]map[string]any{"c": {"registry": reordered}})
		r.expectRefused("a reordered skill list", "skill registry", "check", "-from", "a", "-to", "c")
		r.expectRefused("prepare with a reordered skill list", "skill registry", "prepare", "-candidate", "c")
		if got := r.route(); got.candidate != "" {
			t.Fatalf("the refused prepare changed the route: %+v", got)
		}
		r.manifest = r.writeManifest("undeclared.json", engines, map[string]map[string]any{"c": {"registry": ""}})
		r.expectRefused("a release without a skill list", "c registry", "check", "-from", "a", "-to", "c")
	})

	t.Run("rollback refuses when the writer's clients use another skill list", func(t *testing.T) {
		r := newRig(t)
		r.canary()
		r.promote("b", 1)
		defer r.attest("a", 2)()
		r.manifest = r.writeManifest("clients.json", map[string]*engineProc{"a": r.a, "b": r.b},
			map[string]map[string]any{"b": {"registry": r.reorderedRegistry()}})
		before := r.route()
		r.expectRefused("a rollback under another skill list", "skill registry", "rollback", r.handoffArgs("a", 2)...)
		if after := r.route(); after != before {
			t.Fatalf("the refused rollback changed %+v to %+v", before, after)
		}
	})
}
