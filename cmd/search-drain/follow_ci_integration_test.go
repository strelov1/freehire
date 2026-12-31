//go:build integration

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// Keep the real capture triggers, advisory locks, projection and drain client.
// The standby adds only a release route, process identity and fence to the
// recovery tests' engine. Each request finishes before the next one starts.
type followCIStandby struct {
	*fakeSearchDB
	pool     *pgxpool.Pool
	caps     rollout.Capabilities
	fences   []uint64
	expiries int
}

func followCISetup(t *testing.T) *followCIStandby {
	t.Helper()
	pool := testdb.Pool(t)
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	t.Setenv("FREEHIRE_IGNORE_PAUSE", "1")
	testdb.Exec(t, pool, `INSERT INTO searchdb_rollout (writer,candidate,epoch,phase,fenced)
		VALUES ('a','b',1,'preparing',true)`)
	testdb.Exec(t, pool, `INSERT INTO searchdb_target (release,capture,built,builds,state_id,state_instance)
		VALUES ('b',true,true,1,'index-b','restored')`)
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin'")
	s := &followCIStandby{pool: pool, fakeSearchDB: &fakeSearchDB{fakeIndex: fakeIndex{position: loaded(0)}, audit: inSync(t, pool)}}
	s.caps.State.ID, s.caps.Instance = "index-b", s.position.Instance
	server := httptest.NewServer(http.StripPrefix("/r/b", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.serveStandby(t, w, r)
	})))
	t.Cleanup(server.Close)
	s.url = server.URL
	return s
}

func (s *followCIStandby) serveStandby(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	if r.Header.Get("Authorization") != "Bearer test" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	path := r.URL.Path
	if path == "/capabilities" {
		reply := s.caps
		reply.State.Tasks += int64(s.tasks)
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			t.Error(err)
		}
		return
	}
	if uid, ok := strings.CutPrefix(path, "/tasks/"); ok {
		n, err := strconv.Atoi(uid)
		if err != nil {
			t.Error(err)
		}
		_, _ = fmt.Fprintf(w, `{"uid":%d,"indexUid":"jobs","status":"succeeded"}`, n)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Error(err)
		return
	}
	if r.Method != http.MethodGet && path != "/indexes/jobs/drain-audit" {
		token, err := strconv.ParseUint(r.Header.Get(rollout.FenceHeader), 10, 64)
		if err != nil || token <= rollout.EpochToken(1) || token >= rollout.EpochToken(2) {
			t.Errorf("invalid standby token %d on %s: %v", token, path, err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		s.fences = append(s.fences, token)
	}
	if path == "/indexes/jobs/documents/edit" && bytes.Contains(body, []byte("reality.age_days")) {
		s.expiries++
		s.tasks++
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"taskUid":%d,"indexUid":"jobs","status":"succeeded"}`, s.tasks)
		return
	}
	s.serve(t, w, r, body)
}

func (s *followCIStandby) open(t *testing.T) *follower {
	t.Helper()
	f, err := newFollower(t.Context(), s.pool, "b", s.url+"/", "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.close)
	return f
}

func (s *followCIStandby) target(t *testing.T) rollout.Target {
	t.Helper()
	rows, err := rollout.Targets(t.Context(), s.pool)
	if err != nil {
		t.Fatal(err)
	}
	return rows["b"]
}

func (s *followCIStandby) step(t *testing.T, f *follower) rollout.Target {
	t.Helper()
	state, err := rollout.Load(t.Context(), s.pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.round(t.Context(), state); err != nil {
		t.Fatalf("follow: %v, calls %v", err, s.calls)
	}
	return s.target(t)
}

func (s *followCIStandby) pending(t *testing.T, want int) {
	t.Helper()
	if n := testdb.Count(t, s.pool, "SELECT count(*) FROM searchdb_dirty WHERE target='b'"); n != want {
		t.Fatalf("standby has %d pending changes, want %d", n, want)
	}
}

func TestFollowCIVisibilityAndQueues(t *testing.T) {
	s := followCISetup(t)
	pool := s.pool
	f := s.open(t)
	f.batch = 2
	live, closed := liveJob(t, pool, "live"), liveJob(t, pool, "closed")
	repost, private, deleted := liveJob(t, pool, "repost"), liveJob(t, pool, "private"), liveJob(t, pool, "deleted")
	enqueue(t, pool, live)
	acknowledged(t, pool, live)
	testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
	testdb.Exec(t, pool, "UPDATE jobs SET duplicate_of_role=$1 WHERE id=$2", live, repost)
	testdb.Exec(t, pool, "UPDATE jobs SET is_private=true WHERE id=$1", private)
	testdb.Exec(t, pool, "DELETE FROM jobs WHERE id=$1", deleted)
	s.pending(t, 5)
	target := s.step(t, f)
	if !slices.Equal(s.indexed, []int64{live}) || !slices.Equal(s.closed, []int64{closed}) ||
		!slices.Equal(s.duplicates, []int64{repost}) || !slices.Equal(s.removed, []int64{private, deleted}) {
		t.Fatalf("wrong delivery: %+v", s.fakeIndex)
	}
	if target.CheckedHidden != 4 || target.AttestedSeq != 1 || target.AttestedEpoch != 1 || target.AuditPasses != 1 ||
		target.AuditLastFound != 0 || target.BoundaryAt == nil || target.HeartbeatAt == nil || target.StateTasks != int64(s.tasks) ||
		s.position.Guarded || s.position.Seq != 1 || s.position.Source != "origin" {
		t.Fatalf("incorrect attestation: %+v position %+v", target, s.position)
	}
	s.pending(t, 0)
	if !queued(t, pool, "search_outbox", live) || !queued(t, pool, "search_delete_outbox", private) ||
		testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE claimed_at IS NOT NULL") != 0 {
		t.Fatal("the standby consumed the writer's queue")
	}
	first := s.fences[0]
	if !slices.Equal(slices.Compact(slices.Clone(s.fences)), []uint64{first}) {
		t.Fatalf("round used several tokens: %v", s.fences)
	}
	testdb.Exec(t, pool, "UPDATE jobs SET closed_at=NULL WHERE id=$1", closed)
	testdb.Exec(t, pool, "UPDATE jobs SET is_private=false WHERE id=$1", private)
	target = s.step(t, f)
	if target.CheckedShown != 2 || target.CheckedHidden != 4 || !slices.Contains(s.indexed, closed) ||
		!slices.Contains(s.indexed, private) || s.fences[len(s.fences)-1] <= first {
		t.Fatalf("returns: %+v index %+v fences %v", target, s.fakeIndex, s.fences)
	}
	s.pending(t, 0)
}

func TestFollowCIWaitForMarkingTransaction(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	ctx := t.Context()
	id := liveJob(t, s.pool, "late")
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, "SELECT searchdb_mark(ARRAY[$1]::bigint[], false)", id); err != nil {
		t.Fatal(err)
	}
	target := s.step(t, f)
	if target.AttestedEpoch != 0 || len(s.saves) != 0 || !s.position.Guarded {
		t.Fatalf("uncommitted mark already attested: %+v", target)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	target = s.step(t, f)
	if target.AttestedEpoch != 1 || target.AttestedRevision == 0 || !slices.Equal(s.indexed, []int64{id}) || s.position.Guarded {
		t.Fatalf("committed mark not delivered: %+v index %+v", target, s.fakeIndex)
	}
	s.pending(t, 0)
}

func TestFollowCIRecheckBeforeAttesting(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	id := liveJob(t, s.pool, "stale")
	testdb.Exec(t, s.pool, "UPDATE jobs SET is_private=true WHERE id=$1", id)
	s.audit = func(q auditRequest) []auditSearchDBDocument {
		if slices.Contains(q.IDs, id) {
			return []auditSearchDBDocument{{ID: id}}
		}
		return []auditSearchDBDocument{}
	}
	target := s.step(t, f)
	if len(s.saves) != 0 || target.AttestedEpoch != 0 || target.CheckedHidden != 0 || !s.position.Guarded {
		t.Fatalf("standby still shows private job: %+v", target)
	}
	s.pending(t, 1)
	if testdb.Count(t, s.pool, "SELECT count(*) FROM searchdb_dirty WHERE removal AND job_id=$1", id) != 1 {
		t.Fatal("missing removal")
	}
	s.audit = inSync(t, s.pool)
	target = s.step(t, f)
	if !slices.Equal(s.removed, []int64{id, id}) || target.AttestedEpoch != 1 || s.position.Guarded {
		t.Fatalf("repair did not finish: %+v index %+v", target, s.fakeIndex)
	}
	s.pending(t, 0)
}

func TestFollowCIRestartDuringDelivery(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	id := liveJob(t, s.pool, "restart")
	enqueue(t, s.pool, id)
	s.onCall = func(call string) {
		if call == "index" {
			s.caps.Instance = "process-2"
			s.position.Instance = "process-2"
		}
	}
	if _, err := f.round(t.Context(), rollout.State{Epoch: 1}); err == nil || !strings.Contains(err.Error(), "restarted") {
		t.Fatalf("delivery across processes: %v", err)
	}
	s.pending(t, 1)
	if target := s.target(t); target.Error == "" || target.AttestedEpoch != 0 || len(s.saves) != 0 {
		t.Fatalf("lost failure: %+v", target)
	}
	s.onCall = nil
	target := s.step(t, f)
	if target.Error != "" || target.StateInstance != "process-2" || target.StateTasks != 2 || !slices.Equal(s.indexed, []int64{id, id}) {
		t.Fatalf("missed replay: %+v index %+v", target, s.fakeIndex)
	}
	// The new process already wrote enough tasks to mask its stale backup.
	s.caps.Instance = "process-3"
	s.caps.State.Opened = 1
	s.caps.State.Tasks = 10
	if _, err := f.round(t.Context(), rollout.State{Epoch: 1}); err == nil || !strings.Contains(err.Error(), "restored") {
		t.Fatalf("restored copy accepted: %v", err)
	}
	target = s.target(t)
	if target.Built || target.Builds != 2 || target.AttestedEpoch != 0 || target.AuditPasses != 0 || len(s.saves) != 1 {
		t.Fatalf("stale restore kept attestation: %+v", target)
	}
}

func TestFollowCILockAndBuild(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	ctx := t.Context()
	if other, err := newFollower(ctx, s.pool, "b", s.url, "test"); err == nil {
		other.close()
		t.Fatal("concurrent follower admitted")
	} else if !strings.Contains(err.Error(), "another follower") {
		t.Fatal(err)
	}
	f.close()
	if _, err := f.round(ctx, rollout.State{Epoch: 1}); !errors.Is(err, errLostLock) {
		t.Fatalf("lost lock: %v", err)
	}
	f = s.open(t)
	testdb.Exec(t, s.pool, "UPDATE searchdb_target SET built=false, error='rebuilding'")
	if target := s.step(t, f); target.HeartbeatAt == nil || target.Error != "rebuilding" || len(s.calls) > 0 {
		t.Fatalf("building: %+v", target)
	}
	testdb.Exec(t, s.pool, "UPDATE searchdb_target SET capture=false")
	if _, err := f.round(ctx, rollout.State{Epoch: 1}); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("unregistered follower: %v", err)
	}
}

func TestFollowCIExpiryRepeatsOnRestart(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	testdb.Exec(t, s.pool, "INSERT INTO marker_pass_cursors(pass,after_company) VALUES ($1,'bad')", search.FreshExpiryPass)
	if _, err := f.round(t.Context(), rollout.State{Epoch: 1}); err == nil || !strings.Contains(err.Error(), "freshness expiry") {
		t.Fatalf("invalid cursor: %v", err)
	}
	testdb.Exec(t, s.pool, "UPDATE marker_pass_cursors SET after_company=$2 WHERE pass=$1", search.FreshExpiryPass, time.Now().UTC().Format(time.RFC3339Nano))
	s.step(t, f)
	s.step(t, f)
	if s.expiries != 1 {
		t.Fatalf("expiry repeated %d times", s.expiries)
	}
	s.caps.Instance = "second"
	s.caps.State.Opened = int64(s.tasks)
	s.step(t, f)
	if s.expiries != 2 {
		t.Fatalf("expiry count after restart: %d", s.expiries)
	}
}
