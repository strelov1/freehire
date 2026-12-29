//go:build integration

package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/search/rollout"
)

func (r *coordRig) confirmPause(point string) error {
	r.t.Helper()
	if point == "paused" {
		s := r.state()
		if s.Phase != rollout.Promoting || s.Interrupt != (s.Writer == "b") {
			r.t.Fatalf("bad write pause: %+v", s)
		}
		r.attest()
	}
	return nil
}

func (r *coordRig) verifyRoute(writer, candidate string, epoch int64, proven bool) {
	r.t.Helper()
	s := r.state()
	if s.Writer != writer || s.Candidate != candidate || s.Epoch != epoch || s.Share != 0 || s.Phase != rollout.Canary ||
		s.Interrupt || s.Withdrawn || s.CandidateProven != proven {
		r.t.Fatalf("expected %s writing at epoch %d with %s on standby (proven=%t), got %+v", writer, epoch, candidate, proven, s)
	}
}

func TestCoordHandoffRequeuesPendingChanges(t *testing.T) {
	r := coordNew(t)
	r.start()
	c, ctx := r.c, r.ctx
	c.hook = r.confirmPause
	// One live job and one hard deletion that the new writer has not
	// applied. The old writer also has a claimed deletion awaiting ack.
	r.exec(`INSERT INTO jobs(source,external_id,url,title,company,company_slug,description,
		public_slug,content_hash,role_fingerprint,cities,enrichment,category)
		VALUES('coord','1','https://example.test/1','Developer','Acme','acme','Go developer',
		'acme-dev','h1','fp1',ARRAY['Lisbon'],'{}','backend')`)
	r.exec(`INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal)
		SELECT 'b',id,1,1,false FROM jobs WHERE source='coord'
		ON CONFLICT DO NOTHING`)
	r.exec(`INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal) VALUES('b',501,2,2,true)`)
	r.exec("INSERT INTO search_delete_outbox(job_id,claimed_at) VALUES(502,clock_timestamp())")
	o := handoffOptions{to: "b", expected: 1, maxQueued: 10, timeout: time.Second}
	r.ok(c.handoff(ctx, o))
	r.verifyRoute("b", "a", 2, true)
	got := r.status()
	if old := got.Targets["a"]; !old.Built || old.AttestedEpoch != 0 || old.HeartbeatAt != nil || old.StateID != "a" || old.StateTasks != 10 {
		t.Fatalf("incorrect former writer lineage: %+v", old)
	}
	var upserts, deletes, marked int
	r.ok(c.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM search_outbox o JOIN jobs j ON j.id=o.job_id WHERE source='coord' AND claimed_at IS NULL),
		(SELECT count(*) FROM search_delete_outbox WHERE job_id IN (501,502) AND claimed_at IS NULL),
		(SELECT count(*) FROM searchdb_dirty WHERE target='a' AND job_id=502 AND removal)`).Scan(&upserts, &deletes, &marked))
	if upserts != 1 || deletes != 2 || marked != 1 {
		t.Fatalf("requeued upserts=%d deletes=%d marks for a=%d", upserts, deletes, marked)
	}
	if a, b := r.a.snapshot().Fence, r.b.snapshot().Fence; a != rollout.EpochToken(2) || b != a {
		t.Fatalf("wrong fences a=%d b=%d", a, b)
	}
	// Repeat the request with the original expectation after losing the reply.
	r.ok(c.handoff(ctx, o))
	r.verifyRoute("b", "a", 2, true)
	if !strings.Contains(r.out.String(), "already done") {
		t.Fatal("retry not acknowledged")
	}
	r.ok(c.handoff(ctx, handoffOptions{to: "a", expected: 2, rollback: true, timeout: time.Second}))
	r.verifyRoute("a", "b", 3, false)
	if a, b := r.a.snapshot().Fence, r.b.snapshot().Fence; a != rollout.EpochToken(3) || b != a {
		t.Fatalf("wrong rollback fences a=%d b=%d", a, b)
	}
	r.refuse(c.handoff(ctx, handoffOptions{to: "b", expected: 3, rollback: true}), "has not served as writer")
}

func TestCoordPromotionGate(t *testing.T) {
	r := coordNew(t)
	c, ctx := r.c, r.ctx
	o := handoffOptions{to: "b", expected: 1}
	r.ok(c.init(ctx, "a"))
	r.refuse(c.handoff(ctx, o), "no handoff from phase idle")
	r.start()
	r.refuse(c.handoff(ctx, handoffOptions{to: "b", expected: 2}), "epoch is 1")
	r.refuse(c.handoff(ctx, handoffOptions{to: "other", expected: 1}), "standby is")
	r.refuse(c.handoff(ctx, handoffOptions{to: "b", expected: 1, rollback: true}), "has not served as writer")
	r.b.change(func(p *coordPeer) { p.caps.ReadOnly = true })
	r.refuse(c.handoff(ctx, o), "incompatible releases")
	r.b.change(func(p *coordPeer) { p.caps.ReadOnly = false })
	r.exec("UPDATE searchdb_rollout SET withdrawn=true, note='mismatch'")
	r.refuse(c.handoff(ctx, o), "withdrawn from reads")
	r.ok(c.share(ctx, 0, thresholds{}))
	r.refuse(c.handoff(ctx, o), "serve 100%")
	for _, n := range []int{1, 10, 50, 100} {
		r.ok(c.share(ctx, n, thresholds{}))
	}
	r.exec("UPDATE searchdb_target SET heartbeat_at=NULL WHERE release='b'")
	r.refuse(c.handoff(ctx, o), "follower is not running")
	r.attest()
	r.exec("UPDATE searchdb_target SET audit_last_found=2 WHERE release='b'")
	r.refuse(c.handoff(ctx, o), "the last repaired 2")
	o.maxRepairs = 2
	r.exec("INSERT INTO search_delete_outbox(job_id) VALUES (99)")
	r.refuse(c.handoff(ctx, o), "1 changes queued")
	o.maxQueued = 1
	o.thresholds = thresholds{minRequests: 20}
	r.refuse(c.handoff(ctx, o), "hold at 100%")
	if s := r.state(); s.Writer != "a" || s.Epoch != 1 || s.Phase != rollout.Canary || s.Share != 100 || r.a.snapshot().Fence != rollout.EpochToken(1) {
		t.Fatalf("a precondition failure paused writes: %+v", s)
	}
}

func TestCoordDrainLock(t *testing.T) {
	r := coordNew(t)
	r.start()
	c, ctx := r.c, r.ctx
	tx, err := c.pool.Begin(ctx)
	r.ok(err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", rollout.DrainLock)
	r.ok(err)
	o := handoffOptions{to: "b", expected: 1}
	r.refuse(c.handoff(ctx, o), "drain is still running")
	if s := r.state(); s.Phase != rollout.Canary || s.Epoch != 1 {
		t.Fatalf("interrupted an active drain: %+v", s)
	}
	r.ok(tx.Rollback(ctx))
	c.hook = r.confirmPause
	r.ok(c.handoff(ctx, o))
	r.verifyRoute("b", "a", 2, true)
}

func TestCoordRollbackWhenWriterUnavailable(t *testing.T) {
	r := coordNew(t)
	r.start()
	c, ctx := r.c, r.ctx
	c.hook = r.confirmPause
	r.ok(c.handoff(ctx, handoffOptions{to: "b", expected: 1}))
	r.b.change(func(p *coordPeer) { p.down = true })
	o := handoffOptions{to: "a", expected: 2, rollback: true}
	r.exec("UPDATE searchdb_rollout SET withdrawn=true,note='failed shadow'")
	r.refuse(c.handoff(ctx, o), "failed shadow")
	r.ok(c.share(ctx, 0, thresholds{}))
	prior := r.a.snapshot()
	r.a.change(func(p *coordPeer) { p.down = true })
	r.refuse(c.handoff(ctx, o), "503")
	r.a.change(func(p *coordPeer) { p.down = false })
	for _, name := range []string{"a", "b"} {
		release := c.manifest.Releases[name]
		missing := release
		missing.Registry = ""
		c.manifest.Releases[name] = missing
		r.refuse(c.handoff(ctx, o), name+" skill registry")
		c.manifest.Releases[name] = release
	}
	r.a.change(func(p *coordPeer) { p.caps.Features = nil })
	r.refuse(c.handoff(ctx, o), "lacks write_fence")
	r.a.change(func(p *coordPeer) { p.caps.Features = prior.Features; p.caps.RegistrySHA256 = "wrong" })
	r.refuse(c.handoff(ctx, o), "skill registry differs")
	r.a.change(func(p *coordPeer) { p.caps.RegistrySHA256 = prior.RegistrySHA256 })
	r.verifyRoute("b", "a", 2, true)
	r.out.Reset()
	r.ok(c.handoff(ctx, o))
	r.verifyRoute("a", "b", 3, false)
	if !strings.Contains(r.out.String(), "b is unreachable") || !strings.Contains(r.out.String(), "rebuild them after the rollback") {
		t.Fatalf("operator did not get recovery guidance: %s", r.out.String())
	}
	if b := r.status().Targets["b"]; b.Built || b.StateID != "" || b.AttestedEpoch != 0 {
		t.Fatalf("unreachable writer treated as built: %+v", b)
	}
	if r.a.snapshot().Fence != rollout.EpochToken(3) {
		t.Fatal("returning writer did not fence stale writes")
	}
}

func TestCoordInterruptedPromotionCanResume(t *testing.T) {
	for _, point := range []string{"paused", "reconciled", "committed"} {
		t.Run(point, func(t *testing.T) {
			r := coordNew(t)
			r.start()
			c, ctx := r.c, r.ctx
			stop := errors.New("operator process stopped")
			c.hook = func(at string) error {
				if err := r.confirmPause(at); err != nil {
					return err
				}
				if at == point {
					return stop
				}
				return nil
			}
			o := handoffOptions{to: "b", expected: 1}
			if err := c.handoff(ctx, o); !errors.Is(err, stop) {
				t.Fatalf("did not interrupt at %s: %v", point, err)
			}
			if point != "committed" {
				if s := r.state(); s.Phase != rollout.Promoting || s.Writer != "a" || s.Epoch != 1 {
					t.Fatalf("bad resume state: %+v", s)
				}
				r.refuse(c.finish(ctx, 1), "cannot finish")
			}
			if point == "reconciled" {
				// The engine applied the target fence just before the process died.
				// A fenced follower cannot report a fresh boundary.
				r.b.change(func(p *coordPeer) { p.caps.Fence = rollout.EpochToken(2) })
				r.exec("UPDATE searchdb_target SET error='fenced' WHERE release='b'")
			}
			c.hook = nil
			r.ok(c.handoff(ctx, o))
			r.verifyRoute("b", "a", 2, true)
			if b := r.status().Targets["b"]; b.Error != "" {
				t.Fatalf("left a follower error on writer: %+v", b)
			}
		})
	}
}

func TestCoordInterruptedRollback(t *testing.T) {
	r := coordNew(t)
	r.start()
	c, ctx := r.c, r.ctx
	c.hook = r.confirmPause
	r.ok(c.handoff(ctx, handoffOptions{to: "b", expected: 1}))
	stop := errors.New("operator stopped during rollback")
	c.hook = func(point string) error {
		if point == "paused" {
			return stop
		}
		return nil
	}
	o := handoffOptions{to: "a", expected: 2, rollback: true}
	if err := c.handoff(ctx, o); !errors.Is(err, stop) {
		t.Fatalf("rollback interruption: %v", err)
	}
	if s := r.state(); !s.Interrupt || s.Phase != rollout.Promoting || s.Writer != "b" {
		t.Fatalf("lost rollback intent: %+v", s)
	}
	r.refuse(c.handoff(ctx, handoffOptions{to: "a", expected: 2}), "rollback is in progress")
	r.refuse(c.abort(ctx, 1, "wrong epoch"), "nothing to abort")
	r.exec("UPDATE searchdb_rollout SET withdrawn=true,note='new mismatch'")
	r.refuse(c.handoff(ctx, o), "new mismatch")
	if s := r.state(); s.Writer != "b" || s.Interrupt || !s.Withdrawn || s.Phase != rollout.Canary || s.Epoch != 3 {
		t.Fatalf("withdrawal did not safely resume writes: %+v", s)
	}
	r.ok(c.share(ctx, 0, thresholds{}))
	o.expected = 3
	c.hook = r.confirmPause
	r.ok(c.handoff(ctx, o))
	r.verifyRoute("a", "b", 4, false)
}

// Every refusal after the pause must give the old writer a fresh epoch. Its
// previous token may already have been fenced off by the interrupted handoff.
func TestCoordRefusalAfterPause(t *testing.T) {
	for _, tc := range []struct {
		name   string
		at     string
		change func(*coordRig)
		reason string
	}{
		{"previous boundary", "paused", func(r *coordRig) {
			r.exec(`UPDATE searchdb_target SET boundary_at=(SELECT stepped_at FROM searchdb_rollout) WHERE release='b'`)
		}, "no boundary attested"},
		{"follower error", "paused", func(r *coordRig) {
			r.exec("UPDATE searchdb_target SET error='stopped' WHERE release='b'")
		}, "follower: stopped"},
		{"audit expired", "paused", func(r *coordRig) {
			r.exec("UPDATE searchdb_target SET audit_last_found=3 WHERE release='b'")
		}, "the last repaired 3"},
		{"writer not fenced", "paused", func(r *coordRig) {
			r.a.change(func(p *coordPeer) { p.refuse = true })
		}, "fence a"},
		{"standby not fenced", "reconciled", func(r *coordRig) {
			r.b.change(func(p *coordPeer) { p.refuse = true })
		}, "fence b"},
		{"restore masked by new writes", "reconciled", func(r *coordRig) {
			r.b.change(func(p *coordPeer) { p.caps.Instance = "new-b"; p.caps.State.Opened = 9; p.caps.State.Tasks = 12 })
		}, "lost writes"},
		{"standby build invalidated", "reconciled", func(r *coordRig) {
			r.exec("UPDATE searchdb_target SET built=false WHERE release='b'")
		}, "standby build"},
		{"standby build replaced", "reconciled", func(r *coordRig) {
			r.exec("UPDATE searchdb_target SET builds=builds+1 WHERE release='b'")
		}, "standby build"},
		{"standby attestation cleared", "reconciled", func(r *coordRig) {
			r.exec("UPDATE searchdb_target SET attested_epoch=0 WHERE release='b'")
		}, "standby build"},
		{"gateway withdrawal", "reconciled", func(r *coordRig) {
			r.exec("UPDATE searchdb_rollout SET withdrawn=true,share=0,note='mismatch'")
		}, "standby was withdrawn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := coordNew(t)
			r.start()
			r.c.hook = func(point string) error {
				if err := r.confirmPause(point); err != nil {
					return err
				}
				if point == tc.at {
					tc.change(r)
				}
				return nil
			}
			r.refuse(r.c.handoff(r.ctx, handoffOptions{to: "b", expected: 1}), tc.reason)
			got := r.status()
			s := got.State
			if s.Writer != "a" || s.Epoch != 2 || s.Interrupt || s.Phase != rollout.Canary || s.Share != 0 ||
				!strings.Contains(s.Note, tc.reason) || got.Targets["b"].AttestedEpoch != 0 {
				t.Fatalf("unsafe abort after %s: %+v", tc.name, got)
			}
			r.refuse(r.c.handoff(r.ctx, handoffOptions{to: "b", expected: 1}), "epoch is 2")
		})
	}
}

func TestCoordRollbackBlockedByDrain(t *testing.T) {
	r := coordNew(t)
	r.start()
	c, ctx := r.c, r.ctx
	c.hook = r.confirmPause
	r.ok(c.handoff(ctx, handoffOptions{to: "b", expected: 1}))
	tx, err := c.pool.Begin(ctx)
	r.ok(err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", rollout.DrainLock)
	r.ok(err)
	r.refuse(c.handoff(ctx, handoffOptions{to: "a", expected: 2, rollback: true}), "drain is still running")
	r.verifyRoute("b", "a", 3, true)
	if !strings.Contains(r.state().Note, "drain is still running") {
		t.Fatal("rollback left no reason for the operator")
	}
}

func TestCoordResumedPromotionRechecksEligibility(t *testing.T) {
	r := coordNew(t)
	r.start()
	c, ctx := r.c, r.ctx
	stop := errors.New("paused")
	c.hook = func(point string) error {
		if point == "paused" {
			return stop
		}
		return nil
	}
	o := handoffOptions{to: "b", expected: 1}
	if err := c.handoff(ctx, o); !errors.Is(err, stop) {
		t.Fatalf("pause: %v", err)
	}
	r.exec("UPDATE searchdb_rollout SET withdrawn=true,share=0,note='withdrawn during pause'")
	c.hook = nil
	r.refuse(c.handoff(ctx, o), "withdrawn during pause")
	if s := r.state(); s.Phase != rollout.Canary || !s.Withdrawn || s.Writer != "a" || s.Epoch != 2 {
		t.Fatalf("resumed despite withdrawal: %+v", s)
	}
}
