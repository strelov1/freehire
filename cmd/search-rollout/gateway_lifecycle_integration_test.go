//go:build integration

package main

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// blockGateway holds the selected rows until the gateway's statement waits on
// this transaction. The returned function releases it and joins the worker.
func (r *writeCIRig) blockGateway(lock string, run func()) func() {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	r.must(err)
	r.t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(r.ctx, lock)
	r.must(err)
	done := make(chan struct{})
	go func() {
		defer close(done)
		run()
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !writeCIValue[bool](r, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database()
		AND $1::int=ANY(pg_blocking_pids(pid)))`, tx.Conn().PgConn().PID()) {
		if time.Now().After(deadline) {
			r.t.Fatal("gateway never waited for the locked rows")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return func() {
		r.t.Helper()
		r.must(tx.Commit(r.ctx))
		<-done
	}
}

func TestGatewayFlushKeepsSnapshotsInOrder(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Canary, true)
	step := r.g.view.Load().step()
	count := func(s *stats) { s.Requests++ }
	r.g.observe(step, count)
	release := r.blockGateway("SELECT 1 FROM searchdb_rollout FOR UPDATE", func() { r.g.flush(r.ctx) })
	// The snapshot stays serialized while its UPDATE waits, but observations
	// continue to arrive and the next flush must include them.
	if r.g.flushing.TryLock() {
		r.g.flushing.Unlock()
		t.Error("another snapshot could be written before the first completed")
	}
	r.g.observe(step, count)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.g.flush(r.ctx)
	}()
	release()
	<-done
	r.wantTrue("(stats->>'requests')::int=2 FROM searchdb_rollout")
}

func TestGatewayCancellationLeavesUnstartedSettlementsForRecovery(t *testing.T) {
	r := writeCINew(t)
	for n := int64(1); n <= 3; n++ {
		r.exec("INSERT INTO searchdb_writes(gateway,n,release,token,job_ids) VALUES($1,$2,'a',1,'{}')", r.g.id, n)
		r.g.unsettled(n)
	}
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	release := r.blockGateway("SELECT n FROM searchdb_writes FOR UPDATE", func() { r.g.settleAnswered(ctx) })
	cancel()
	release()
	if len(r.g.answered) != 2 || len(r.ids(writeCILeft)) != 2 {
		t.Fatalf("after cancellation, pending %v and recorded %v, want two", r.g.answered, r.ids(writeCILeft))
	}
	r.g.settleAnswered(r.ctx)
	r.wantIDs(writeCILeft)
}

func TestGatewayListenerFailureStopsWorkers(t *testing.T) {
	for _, failing := range []string{"http", "native"} {
		t.Run(failing, func(t *testing.T) {
			x := readCISetup(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			listen := func(name string) net.Listener {
				t.Helper()
				var cfg net.ListenConfig
				l, err := cfg.Listen(ctx, "tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = l.Close() })
				if name == failing {
					_ = l.Close()
				}
				return l
			}
			err := x.serve(ctx, listen("http"), listen("native"))
			if !errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				t.Fatalf("listener failure: got %v, parent %v", err, ctx.Err())
			}
		})
	}
}
