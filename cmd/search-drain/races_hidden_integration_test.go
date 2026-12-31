//go:build integration

package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// confirmationRound hides an ID that no job and no engine has, and waits until
// it is confirmed: a confirmation has then run that looked after this call, and
// has decided every job it could. release, a WITH clause or nothing, runs in the
// same statement, so that the job it frees is decided in the same round.
func (r *rig) confirmationRound(release string, args ...any) {
	r.t.Helper()
	const control = "900000000"
	r.exec(release+" INSERT INTO searchdb_hidden (job_id, revision) VALUES ("+control+", nextval('searchdb_revision'))", args...)
	r.eventually(10*time.Second, "a confirmation runs", func() string {
		if r.count("SELECT count(*) FROM searchdb_hidden WHERE job_id="+control+" AND NOT applied") != 0 {
			return "the control removal is pending"
		}
		return ""
	})
}

// Jobs that stopped being public stay out of every reply.
func raceHidden(t *testing.T) {
	t.Helper()
	// The copy would bring the job back, and the follower's marks are gone.
	t.Run("a standby restored from before a removal is rebuilt", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		follow := r.command(r.drainBin, r.producerEnv("b", r.gatewayURL, r.gatewayKey))
		if code, out := follow(); code != 0 || r.target("b").StateID == "" {
			t.Fatalf("the follower did not attest: %d %s", code, out)
		}
		restored := filepath.Join(r.dir, "restored-b")
		r.ok(os.CopyFS(restored, os.DirFS(r.b.state)))
		private := r.jobs[0]
		r.privatise(private)
		follow = r.command(r.drainBin, r.producerEnv("b", r.gatewayURL, r.gatewayKey))
		if code, out := follow(); code != 0 || r.stillListed(r.b, private) != "" {
			t.Fatalf("the follower did not drop it: %d %s", code, out)
		}
		r.b.kill()
		r.b.state = restored
		r.b.restart()
		follow = r.command(r.drainBin, r.producerEnv("b", r.gatewayURL, r.gatewayKey))
		if code, out := follow(); code == 0 || !strings.Contains(out, "replaced or restored") || r.target("b").Built {
			t.Fatalf("the restored copy passed: %d %s", code, out)
		}
	})

	t.Run("private and deleted jobs leave every read at once", func(t *testing.T) {
		r := newRig(t)
		private, deleted := r.jobs[0], r.jobs[2]
		stale := r.document(private)
		before := r.generation()
		r.exec("UPDATE jobs SET is_private=true, updated_at=clock_timestamp() WHERE id=$1", private)
		r.exec("DELETE FROM jobs WHERE id=$1", deleted)
		for _, id := range []int64{private, deleted} {
			if r.stillListed(r.a, id) == "" {
				t.Fatalf("the engine already dropped %d, so this proves nothing about reads", id)
			}
		}
		r.expectInvisible("before the drain ran", private, deleted)
		// Without the gateway nothing would keep them out of reads.
		r.expectRefused("detach while the engine holds them", "hidden jobs", "detach")
		r.eventually(5*time.Second, "the cache generation moves", func() string {
			if now := r.generation(); now == before {
				return now
			}
			return ""
		})
		if n := r.count("SELECT count(*) FROM search_delete_outbox WHERE job_id = ANY($1)", []int64{private, deleted}); n != 2 {
			t.Fatalf("%d of the 2 removals are queued", n)
		}
		r.drainOnce("a", r.gatewayURL, r.gatewayKey)
		r.eventually(10*time.Second, "the engine drops both", func() string {
			return r.stillListed(r.a, private) + r.stillListed(r.a, deleted)
		})
		r.eventually(10*time.Second, "the gateway confirms both removals", func() string {
			if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE NOT applied"); n != 0 {
				return fmt.Sprintf("%d pending", n)
			}
			return ""
		})
		r.expectInvisible("after the drain", private, deleted)
		r.eventually(10*time.Second, "confirmed rows are folded away", func() string {
			if n := r.count("SELECT count(*) FROM searchdb_hidden"); n != 0 {
				return fmt.Sprintf("%d rows", n)
			}
			return ""
		})
		if now := r.generation(); now == before {
			t.Fatalf("folding brought the cache generation %q back", now)
		}
		// A producer that read the job while it was public writes it back.
		if status := r.gatewayStatus(http.MethodPost, "/indexes/jobs/documents", stale,
			map[string]string{rollout.ReleaseHeader: "a"}); status != http.StatusAccepted {
			t.Fatalf("a late full write: %d", status)
		}
		r.expectInvisible("after a late full write", private, deleted)
		r.eventually(10*time.Second, "the removal is queued again", func() string {
			if r.count("SELECT count(*) FROM search_delete_outbox WHERE job_id=$1", private) != 1 {
				return "not queued"
			}
			return ""
		})
		r.drainOnce("a", r.gatewayURL, r.gatewayKey)
		r.eventually(10*time.Second, "the gateway confirms it again", func() string {
			if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE NOT applied"); n != 0 {
				return fmt.Sprintf("%d pending", n)
			}
			return r.stillListed(r.a, private)
		})
		if status := r.gatewayStatus(http.MethodPost, "/r/b/indexes/jobs/search", searchBody(""), nil); status != http.StatusNotFound {
			t.Fatalf("a release outside the rollout answered jobs reads with %d", status)
		}
		// Detach hands every unqueued change to the drain, however many.
		r.exec(`INSERT INTO searchdb_dirty (target, job_id, revision, first_revision, removal)
			SELECT 'a', n, n, n, true FROM generate_series(1000000, 1005999) n`)
		r.coordinate(0, "detach")
		if n := r.count("SELECT count(*) FROM search_delete_outbox WHERE job_id >= 1000000"); n != 6000 {
			t.Fatalf("detach queued %d of 6000 changes", n)
		}
	})

	t.Run("a job the standby still holds stays hidden", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.step(0)
		private := r.jobs[0]
		r.exec("UPDATE jobs SET is_private=true, updated_at=clock_timestamp() WHERE id=$1", private)
		r.drainOnce("a", r.gatewayURL, r.gatewayKey)
		r.eventually(10*time.Second, "the writer drops it", func() string { return r.stillListed(r.a, private) })
		r.eventually(10*time.Second, "only B's mark holds the job back", func() string {
			if n := r.count(`SELECT (SELECT count(*) FROM search_delete_outbox WHERE job_id=$1)
				+ (SELECT count(*) FROM searchdb_dirty WHERE job_id=$1 AND target<>'b')`, private); n != 0 {
				return fmt.Sprintf("%d queued or marked", n)
			}
			return ""
		})
		// The follower's marks are gone, as if delivered, but B holds it still.
		r.confirmationRound("WITH delivered AS (DELETE FROM searchdb_dirty WHERE target='b')")
		if r.stillListed(r.b, private) == "" {
			t.Fatal("B dropped it, so this proves nothing")
		}
		if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE NOT applied"); n != 1 {
			t.Fatalf("the job was confirmed while B holds it: %d pending", n)
		}
		r.expectInvisible("while B holds it", private)
		r.expectHidden("while B holds it", "/r/b/indexes/jobs/search", nil, private)
	})

	t.Run("a candidate that hangs while fenced holds up no writes", func(t *testing.T) {
		r := newRig(t)
		b := r.proxy(r.b)
		r.manifest = r.writeManifest("proxy.json", map[string]*engineProc{"a": r.a, "b": r.b},
			map[string]map[string]any{"b": {"http": b.url}})
		stalled, proceed := b.hold(request(http.MethodPost, "/fence"), false)
		prepared := r.background("prepare", "-candidate", "b")
		stalled()
		select {
		case status := <-r.write(r.document(r.jobs[0])):
			if status != http.StatusAccepted {
				t.Fatalf("a write while the candidate hangs: %d", status)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("writes wait for the hung candidate")
		}
		proceed()
		if result := <-prepared; result.code != 0 {
			t.Fatalf("prepare exited %d:\n%s", result.code, result.out)
		}
	})

	t.Run("a write on its way keeps its job pending", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		private := r.jobs[0]
		// A producer read the job while it was public and writes it now.
		stale := r.document(private)
		r.privatise(private)
		arrived, deliver := a.hold(request(http.MethodPost, "/indexes/jobs/documents"), false)
		wrote := r.write(stale)
		arrived()
		r.drainUntilDropped(private)
		r.confirmationRound("")
		if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE job_id=$1 AND NOT applied", private); n != 1 {
			t.Fatal("confirmed while the write is on its way")
		}
		deliver()
		if status := <-wrote; status != http.StatusAccepted {
			t.Fatalf("the late write: %d", status)
		}
		r.expectInvisible("after the write landed", private)
		r.drainUntilDropped(private)
		r.confirmed()
	})

	t.Run("a confirmation that straddles a write does not confirm it", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		private := r.jobs[0]
		stale := r.document(private)
		// A mark nobody delivers keeps confirmations away until the case lets one in.
		r.exec("INSERT INTO searchdb_target (release, capture) VALUES ('none', false)")
		r.exec("INSERT INTO searchdb_dirty (target, job_id, revision, first_revision, removal) VALUES ('none', $1, 0, 0, true)", private)
		r.privatise(private)
		r.drainUntilDropped(private)
		// This confirmation looks before the write is sent and decides after it landed.
		looked, decide := a.hold(request(http.MethodPost, "/indexes/jobs/documents/fetch"), true)
		r.exec("DELETE FROM searchdb_dirty WHERE target='none'")
		looked()
		since := time.Now()
		if status := <-r.write(stale); status != http.StatusAccepted {
			t.Fatalf("a late full write: %d", status)
		}
		decide()
		if took := time.Since(since); took > time.Second {
			t.Fatalf("the confirmation may have timed out after %s: this proves nothing", took)
		}
		// Confirmations run one at a time: the next one ends after the straddling one.
		r.confirmationRound("")
		if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE job_id=$1 AND NOT applied", private); n != 1 {
			t.Fatal("confirmed by a look taken before the write")
		}
		r.expectInvisible("after the write landed", private)
	})

	// A read takes the hidden list first and asks the engine after: a write that
	// lands between the two puts a confirmed job back behind that list.
	for name, header := range map[string]map[string]string{"": nil, ", asked of the writer": {rollout.ReadHeader: "writer"}} {
		t.Run("a read overtaken by a late write does not show the job"+name, func(t *testing.T) {
			r := newRig(t)
			a := r.behindProxy()
			private := r.jobs[0]
			stale := r.document(private)
			r.privatise(private)
			r.drainUntilDropped(private)
			r.confirmed()
			arrived, release := a.hold(request(http.MethodPost, "/indexes/jobs/search"), false)
			done := make(chan []byte, 1)
			go func() {
				resp, data, err := r.gatewayRequest(http.MethodPost, "/indexes/jobs/search", searchBody(""), header)
				if err != nil || resp.StatusCode != http.StatusOK {
					data = nil
				}
				done <- data
			}()
			arrived()
			if status := <-r.write(stale); status != http.StatusAccepted {
				t.Fatalf("a late full write: %d", status)
			}
			release()
			ids, err := hitIDs(<-done)
			r.ok(err)
			if len(ids) == 0 || slices.Contains(ids, private) {
				t.Fatalf("the read answered %v, hidden: %d", ids, private)
			}
		})
	}

	// PostgreSQL slow to answer: no jobs read may fall back to an older list.
	t.Run("jobs reads fail while the hidden jobs cannot be read", func(t *testing.T) {
		r := newRig(t)
		private := r.jobs[0]
		r.read("Engineer") // a list from before the change
		r.privatise(private)
		release := r.hold("LOCK TABLE searchdb_hidden IN ACCESS EXCLUSIVE MODE")
		r.expectUnreadable("while the hidden jobs cannot be read")
		release()
		r.expectInvisible("once they can", private)
	})

	t.Run("a fallback after a hung standby leaves out a job hidden meanwhile", func(t *testing.T) {
		r := newRig(t)
		b := r.proxy(r.b)
		r.manifest = r.writeManifest("proxy.json", map[string]*engineProc{"a": r.a, "b": r.b},
			map[string]map[string]any{"b": {"http": b.url}})
		r.gateway.stop(syscall.SIGTERM)
		r.startGateway()
		r.canary()
		private := r.jobs[0]
		arrived, release := b.hold(request(http.MethodPost, "/indexes/jobs/search"), false)
		type answer struct {
			release string
			status  int
			data    []byte
		}
		done := make(chan answer, 1)
		go func() {
			resp, data, err := r.gatewayRequest(http.MethodPost, "/indexes/jobs/search", searchBody("Engineer"), nil)
			if err != nil {
				done <- answer{}
				return
			}
			done <- answer{resp.Header.Get(rollout.ReleaseHeader), resp.StatusCode, data}
		}()
		arrived()
		r.privatise(private)
		// The attempt on the standby times out and the writer answers.
		got := <-done
		release()
		if got.status != http.StatusOK || got.release != "a" {
			t.Fatalf("the fallback answered %d from %q: %s", got.status, got.release, got.data)
		}
		ids, err := hitIDs(got.data)
		r.ok(err)
		if slices.Contains(ids, private) {
			t.Fatalf("the fallback shows job %d, hidden before it was asked: %v", private, ids)
		}
	})

	// A closed job leaves the index, so its hard deletion queues nothing that
	// would mark it: only a write made before it closed can bring it back.
	t.Run("a write made before a deleted job closed does not bring it back", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		deleted := r.jobs[0]
		open := r.document(deleted)
		r.closeJob(deleted)
		r.drainQueues()
		r.exec("DELETE FROM jobs WHERE id=$1", deleted)
		r.drainQueues()
		before := r.generation()
		// Applied by the engine, the answer still on its way.
		applied, answer := a.hold(request(http.MethodPost, "/indexes/jobs/documents"), true)
		wrote := r.write(open)
		applied()
		r.expectInvisible("while the old write is unanswered", deleted)
		answer()
		if status := <-wrote; status != http.StatusAccepted {
			t.Fatalf("the old write: %d", status)
		}
		r.expectInvisible("after the old write", deleted)
		r.drainUntilDropped(deleted)
		r.confirmed()
		r.expectInvisible("once removed", deleted)
		if now := r.generation(); now == before {
			t.Fatalf("the cache generation stayed %q", now)
		}
		r.coordinate(0, "detach")
	})

	t.Run("a job deleted while a write is on its way is hidden at once", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		deleted := r.jobs[0]
		open := r.document(deleted)
		arrived, deliver := a.hold(request(http.MethodPost, "/indexes/jobs/documents"), false)
		wrote := r.write(open)
		arrived()
		r.closeJob(deleted)
		r.drainQueues()
		r.exec("DELETE FROM jobs WHERE id=$1", deleted)
		// Before the engine applies the write, so that no answer is needed to hide it.
		if n := r.count("SELECT count(*) FROM searchdb_hidden WHERE job_id=$1 AND NOT applied", deleted); n != 1 {
			t.Fatal("the deletion left no mark while the write was on its way")
		}
		deliver()
		if status := <-wrote; status != http.StatusAccepted {
			t.Fatalf("the late write: %d", status)
		}
		r.expectInvisible("after the write landed", deleted)
		r.drainUntilDropped(deleted)
		r.confirmed()
	})

	t.Run("a removal given up during an upgrade is retried", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.step(0)
		private := r.jobs[0]
		r.privatise(private)
		// The drain gave up on the removal; the writer's mark of the change stays.
		r.exec("UPDATE search_delete_outbox SET failed_at=clock_timestamp(), attempts=100 WHERE job_id=$1", private)
		if n := r.count("SELECT count(*) FROM searchdb_dirty WHERE target='a' AND job_id=$1", private); n != 1 {
			t.Fatalf("%d marks of the writer: this proves nothing", n)
		}
		r.eventually(10*time.Second, "the removal is queued again", func() string {
			if r.count("SELECT count(*) FROM search_delete_outbox WHERE job_id=$1 AND failed_at IS NULL", private) != 1 {
				return "still given up"
			}
			return ""
		})
		r.drainUntilDropped(private)
		r.eventually(10*time.Second, "the writer's mark clears", func() string {
			if n := r.count("SELECT count(*) FROM searchdb_dirty WHERE target='a' AND job_id=$1", private); n != 0 {
				return "still marked"
			}
			return ""
		})
		r.followerDrops(private)
		r.confirmed()
		r.coordinate(0, "finish", "-expected-epoch", "1")
		r.coordinate(0, "detach")
	})
}
