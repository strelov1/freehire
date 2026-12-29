//go:build integration

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// raceRestores: the standby's engine restarts, from its own state or from an
// older copy of it, while it is written to or after it was confirmed.
func raceRestores(t *testing.T) {
	t.Helper()
	t.Run("a standby restored during a delivery does not lose it", func(t *testing.T) {
		r := newRig(t)
		proxy := r.behindProxyOf(r.b)
		r.prepare()
		r.followed("warm")
		backup := r.backup(r.b)
		builds := r.target("b").Builds
		r.rename(r.jobs[0], "Renamed Engineer")
		wait, release := proxy.hold(readAfter("/indexes/jobs/documents"), false)
		following := r.following()
		wait()
		if diff := r.listingDiff(r.b); diff != "" {
			t.Fatalf("the delivery was not applied: %s", diff)
		}
		r.restore(r.b, backup)
		release()
		if got := <-following; got.code == 0 || !strings.Contains(got.out, "restarted while") {
			t.Fatalf("the follower recorded a delivery to a replaced process: %d %s", got.code, got.out)
		}
		if n := r.count("SELECT count(*) FROM searchdb_dirty WHERE target='b'"); n != 1 {
			t.Fatalf("the lost delivery is pending %d times, not once", n)
		}
		r.followed("again")
		r.caughtUp("after the restore", builds)
	})

	t.Run("a standby restarted during a delivery takes it again without a rebuild", func(t *testing.T) {
		r := newRig(t)
		proxy := r.behindProxyOf(r.b)
		r.prepare()
		r.followed("warm")
		builds := r.target("b").Builds
		r.rename(r.jobs[0], "Renamed Engineer")
		wait, release := proxy.hold(readAfter("/indexes/jobs/documents"), false)
		following := r.following()
		wait()
		r.b.kill()
		r.b.restart()
		release()
		if got := <-following; got.code == 0 {
			t.Fatalf("the follower recorded a delivery to a replaced process: %s", got.out)
		}
		r.followed("again")
		r.caughtUp("after the restart", builds)

		// With nothing to deliver, a restart only changes the process noted.
		process := r.target("b").StateInstance
		r.b.kill()
		r.b.restart()
		r.followed("after an idle restart")
		r.caughtUp("after an idle restart", builds)
		if r.target("b").StateInstance == process {
			t.Fatal("the new process was not noted")
		}
	})

	// A round may deliver and still not attest. Its writes carry the count past
	// what the new process opened with, so unless the process was noted first
	// the next round would take that for a restored copy.
	t.Run("a restarted standby is kept while its attestation waits", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.followed("warm")
		before := r.target("b")
		r.b.kill()
		r.b.restart()

		marking, err := r.pool.Begin(r.ctx)
		r.ok(err)
		defer marking.Rollback(context.Background())
		_, err = db.New(marking).CloseJobByID(r.ctx, r.jobs[1])
		r.ok(err)
		r.rename(r.jobs[0], "Renamed Engineer")
		r.followed("delivering past a held change")
		r.followed("the round after")
		if at := r.target("b").AttestedRevision; at != before.AttestedRevision {
			t.Fatalf("attested past an uncommitted change: revision %d", at)
		}
		r.ok(marking.Commit(r.ctx))
		r.followed("after the change committed")
		r.caughtUp("after the change committed", before.Builds)
	})

	// The expiry edits documents in place and marks no job, so a process that
	// may hold an older copy gets it again.
	t.Run("a restarted standby gets the freshness expiry again", func(t *testing.T) {
		r := newRig(t)
		proxy := r.behindProxyOf(r.b)
		r.prepare()
		var edits atomic.Int64
		proxy.hold(func(req *http.Request) bool {
			if strings.HasSuffix(req.URL.Path, "/documents/edit") {
				edits.Add(1)
			}
			return false
		}, false)
		r.ok(db.New(r.pool).SetMarkerPassCursor(r.ctx, db.SetMarkerPassCursorParams{
			Pass: search.FreshExpiryPass, AfterCompany: time.Now().UTC().Format(time.RFC3339Nano),
		}))
		defer r.follow("b").stop(syscall.SIGKILL)
		repeated := func(n int64) {
			t.Helper()
			r.eventually(20*time.Second, "the follower repeats the expiry", func() string {
				if got := edits.Load(); got < n {
					return fmt.Sprintf("%d times", got)
				}
				return ""
			})
			time.Sleep(time.Second) // several more rounds
			if got := edits.Load(); got != n {
				t.Fatalf("repeated %d times, not %d", got, n)
			}
		}
		repeated(1)
		r.b.kill()
		r.b.restart()
		repeated(2)
	})

	// Its own writes take the copy's count past the recorded one: only the count
	// it opened with shows what it lacks.
	t.Run("a restored copy whose own writes passed the record is rebuilt", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.followed("warm")
		backup := r.backup(r.b)
		r.rename(r.jobs[0], "Renamed Engineer")
		r.followed("delivery")
		r.restore(r.b, backup)
		fence := fmt.Sprintf(`{"token":%d}`, rollout.EpochToken(1)|1<<30)
		for range 3 {
			if status := r.engineWrite(r.b, "/fence", fence, ""); status != http.StatusOK {
				t.Fatalf("a write to the copy: %d", status)
			}
		}
		var caps rollout.Capabilities
		r.ok(json.Unmarshal(r.engineDo(http.MethodGet, r.b, "/capabilities", ""), &caps))
		if recorded := r.target("b").StateTasks; caps.State.Tasks <= recorded {
			t.Fatalf("the copy counts %d, not past the recorded %d", caps.State.Tasks, recorded)
		}
		r.expectRebuild("after the restore")
	})

	// A companies or suggestions build records the state it went to.
	t.Run("a build on a restored standby does not hide the restore", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.followed("warm")
		backup := r.backup(r.b)
		r.rename(r.jobs[0], "Renamed Engineer")
		r.followed("delivery")
		r.restore(r.b, backup)
		// The copy and the original share an identity, so nothing is recorded
		// on either until the standby starts empty. A build is refused as it
		// starts, not once it has sent everything.
		for range 2 {
			err := r.buildCompanies(r.gatewayURL+"/r/b", r.gatewayKey)
			if err == nil || !strings.Contains(err.Error(), "create index") || !strings.Contains(err.Error(), "restored copy") {
				t.Fatalf("a build on a restored copy: %v", err)
			}
			if r.target("b").Built {
				t.Fatal("the restored copy still counts as built")
			}
		}
	})

	// The follower confirms deliveries while the gateway records a build: what
	// the engine answered before them must not look like a lost state.
	t.Run("a delivery during a standby build is not taken for a restore", func(t *testing.T) {
		r := newRig(t)
		proxy := r.behindProxyOf(r.b)
		r.prepare()
		r.followed("warm")
		builds := r.target("b").Builds
		wait, release := proxy.hold(readAfter("/swap-indexes"), true)
		building := make(chan error, 1)
		go func() { building <- r.buildCompanies(r.gatewayURL+"/r/b", r.gatewayKey) }()
		wait()
		r.rename(r.jobs[0], "Renamed Engineer")
		r.followed("during the build")
		release()
		if err := <-building; err != nil {
			t.Fatal(err)
		}
		r.caughtUp("after the build", builds)
	})

	// Attesting opens the engine's reads: a copy restored after the deliveries
	// must not get that far.
	t.Run("a standby restored before it is attested is not opened", func(t *testing.T) {
		r := newRig(t)
		proxy := r.behindProxyOf(r.b)
		r.prepare()
		r.followed("warm")
		backup := r.backup(r.b)
		r.rename(r.jobs[0], "Renamed Engineer")
		wait, release := proxy.hold(requestAfter("/indexes/jobs/documents", "/indexes/jobs/drain-position"), false)
		following := r.following()
		wait()
		r.restore(r.b, backup)
		release()
		if got := <-following; got.code == 0 {
			t.Fatalf("the follower attested a restored copy: %s", got.out)
		}
		if diff := r.listingDiff(r.b); diff != "b: status 503" {
			t.Fatalf("the restored copy serves reads: %q", diff)
		}
	})

	// The record is judged as it stands when the process is noted, not as it was
	// read before the standby answered.
	t.Run("a record made while the standby was asked is not passed over", func(t *testing.T) {
		r := newRig(t)
		r.prepare()
		r.followed("warm")
		read := r.target("b")
		// Meanwhile a build recorded more, and the standby came back from a
		// copy without it.
		r.exec("UPDATE searchdb_target SET state_tasks=state_tasks+1 WHERE release='b'")
		caps := rollout.Capabilities{Instance: "restored"}
		caps.State.ID, caps.State.Opened, caps.State.Tasks = read.StateID, read.StateTasks, read.StateTasks
		f := &follower{pool: r.pool, release: "b"}
		if err := f.sameState(r.ctx, read, caps); err == nil {
			t.Fatal("noted a process the record had passed")
		}
		if got := r.target("b").StateInstance; got != read.StateInstance {
			t.Fatalf("noted %s", got)
		}
	})

	t.Run("a build answered by another process is not recorded", func(t *testing.T) {
		r := newRig(t)
		proxy := r.behindProxyOf(r.b)
		r.prepare()
		wait, release := proxy.hold(readAfter("/indexes/jobs_rebuild/publish"), false)
		env := append(r.producerEnv("b", r.gatewayURL+"/r/b", r.gatewayKey), "FREEHIRE_SEARCHDB_STANDBY=1")
		run := r.command(r.reindexBin, env)
		building := make(chan outcome, 1)
		go func() {
			code, out := run()
			building <- outcome{code, out}
		}()
		wait()
		r.b.kill()
		r.b.restart()
		release()
		if got := <-building; got.code == 0 {
			t.Fatalf("the build succeeded across a restart: %s", got.out)
		}
		if r.target("b").Built {
			t.Fatal("recorded a build that another process answered for")
		}
		r.standbyBuild("b")
		if !r.target("b").Built {
			t.Fatal("the repeated build was not recorded")
		}
	})

	t.Run("a standby restored after it attested is not promoted", func(t *testing.T) {
		r := newRig(t)
		proxy := r.behindProxyOf(r.b)
		r.canary()
		r.followed("warm")
		backup := r.backup(r.b)
		r.rename(r.jobs[0], "Renamed Engineer")
		r.followed("delivery")
		follower := r.follow("b")
		wait, release := proxy.hold(request(http.MethodPost, "/fence"), false)
		promoting := r.background("promote", r.handoffArgs("b", 1)...)
		wait()
		follower.stop(syscall.SIGKILL)
		r.restore(r.b, backup)
		release()
		if got := <-promoting; got.code == 0 || !strings.Contains(got.out, "lost writes") {
			t.Fatalf("promoted a restored standby: %d %s", got.code, got.out)
		}
		if state := r.state(); state.Writer != "a" || state.Epoch != 2 || state.Phase != rollout.Canary {
			t.Fatalf("after the refusal: %+v", state)
		}
	})
}

// raceDelayed: a write the gateway sent reaches the engine after the gateway is
// gone.
func raceDelayed(t *testing.T) {
	t.Helper()
	t.Run("a write sent before prepare is refused after detach", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		private := r.jobs[0]
		arrived, lose, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"), http.StatusBadGateway)
		wrote := r.write(r.document(private))
		arrived()
		lose()
		<-wrote
		r.prepare()
		r.settled("true")
		r.drainQueues()
		r.confirmed()
		r.coordinate(0, "finish", "-expected-epoch", "1")
		r.coordinate(0, "detach")
		r.gateway.stop(syscall.SIGTERM)
		r.privatise(private)
		r.drainOnce("", r.a.url(), r.a.key)
		if listed := r.stillListed(r.a, private); listed != "" {
			t.Fatalf("the privatised job stayed: %s", listed)
		}
		if status := deliver(); status != http.StatusConflict {
			t.Fatalf("the delayed write after detach: %d", status)
		}
		if listed := r.stillListed(r.a, private); listed != "" {
			t.Fatalf("the delayed write brought a private job back: %s", listed)
		}
	})

	t.Run("a detach with nothing prepared refuses the gateway's delayed writes, every time", func(t *testing.T) {
		r := newRig(t)
		a := r.behindProxy()
		document := r.document(r.jobs[1])
		answered := func(when string, want int) {
			t.Helper()
			if status := <-r.write(document); status != want {
				t.Fatalf("%s: a write through the gateway: %d, want %d", when, status, want)
			}
		}
		for range 2 {
			arrived, lose, deliver := a.delay(request(http.MethodPost, "/indexes/jobs/documents"), http.StatusBadGateway)
			wrote := r.write(document)
			arrived()
			lose()
			<-wrote
			r.coordinate(0, "detach")
			if status := deliver(); status != http.StatusConflict {
				t.Fatalf("the delayed write after detach: %d", status)
			}
			// Nothing it sent now could be refused once the clients write to
			// the engine themselves, so it sends nothing.
			answered("after detach", http.StatusServiceUnavailable)
			// A client that reaches the engine itself carries no stamp.
			if status := r.engineWrite(r.a, "/indexes/jobs/documents", `[]`, ""); status != http.StatusAccepted {
				t.Fatalf("a direct write: %d", status)
			}
			r.coordinate(0, "init", "-writer", "a")
			answered("after init ran again", http.StatusAccepted)
		}
		// A rollout state older than the engine, as a recreated one is.
		r.exec("UPDATE searchdb_rollout SET epoch=1")
		r.coordinate(0, "init", "-writer", "a")
		answered("with an old state initialised again", http.StatusAccepted)
		r.coordinate(0, "detach")
		r.prepare()
		answered("after a prepare that followed a detach", http.StatusAccepted)
	})

	// The rollout row can be older than the engine, as after PostgreSQL is
	// restored: the engine may still fence with a later epoch.
	t.Run("init goes past a fence the writer still holds", func(t *testing.T) {
		r := newRig(t)
		if status := r.engineWrite(r.a, "/fence", fmt.Sprintf(`{"token":%d}`, rollout.EpochToken(5)), ""); status != http.StatusOK {
			t.Fatalf("fence: %d", status)
		}
		r.coordinate(0, "init", "-writer", "a")
		r.routed()
		if status := <-r.write(r.document(r.jobs[1])); status != http.StatusAccepted {
			t.Fatalf("a write through the gateway: %d", status)
		}
		r.coordinate(0, "detach")
	})
}

// readAfter matches the capabilities read that follows a request of path: the
// one that decides whether what path did is recorded.
func readAfter(path string) func(*http.Request) bool {
	return requestAfter(path, "/capabilities")
}

// requestAfter matches the first request of then that follows one of path.
func requestAfter(path, then string) func(*http.Request) bool {
	var passed atomic.Bool
	return func(req *http.Request) bool {
		if req.URL.Path == path {
			passed.Store(true)
		}
		return passed.Load() && req.URL.Path == then
	}
}

// following runs one round of the standby's drain in the background.
func (r *rig) following() <-chan outcome {
	run := r.command(r.drainBin, r.producerEnv("b", r.gatewayURL, r.gatewayKey))
	done := make(chan outcome, 1)
	go func() {
		code, out := run()
		done <- outcome{code, out}
	}()
	return done
}

func (r *rig) followed(when string) {
	r.t.Helper()
	if got := <-r.following(); got.code != 0 {
		r.t.Fatalf("%s: the follower exited %d:\n%s", when, got.code, got.out)
	}
}

func (r *rig) backup(e *engineProc) string {
	r.t.Helper()
	dir := filepath.Join(r.t.TempDir(), "state-"+e.name)
	r.ok(os.CopyFS(dir, os.DirFS(e.state)))
	return dir
}

func (r *rig) restore(e *engineProc, from string) {
	r.t.Helper()
	e.kill()
	e.state = from
	e.restart()
}

// rename changes a title within the second its document already shows, which
// the audit cannot tell apart.
func (r *rig) rename(id int64, title string) {
	r.t.Helper()
	r.exec("UPDATE jobs SET title=$2, updated_at=date_trunc('second',updated_at)+interval '999999 microseconds' WHERE id=$1",
		id, title)
	r.exec("SELECT searchdb_mark(ARRAY[$1]::bigint[], false)", id)
}

// caughtUp: the standby holds what PostgreSQL says, with no rebuild in between.
func (r *rig) caughtUp(when string, builds int64) {
	r.t.Helper()
	if diff := r.listingDiff(r.b); diff != "" {
		r.t.Fatalf("%s: %s", when, diff)
	}
	target := r.target("b")
	if dirty := r.count("SELECT count(*) FROM searchdb_dirty WHERE target='b'"); dirty != 0 || !target.Built || target.Builds != builds {
		r.t.Fatalf("%s: %d pending, built %t, builds %d then %d", when, dirty, target.Built, builds, target.Builds)
	}
}

// expectRebuild runs the follower, which must give up on the standby's state.
func (r *rig) expectRebuild(when string) {
	r.t.Helper()
	if got := <-r.following(); got.code == 0 || !strings.Contains(got.out, "replaced or restored") {
		r.t.Fatalf("%s: the follower kept the state: %d %s", when, got.code, got.out)
	}
	if r.target("b").Built {
		r.t.Fatalf("%s: the standby still counts as built", when)
	}
}
