//go:build integration

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// A writer acknowledgment must clear only its own revision. The standby
// follows the new revision even after the original outbox entry has gone.
func TestFollowCIRolesAndHandoff(t *testing.T) {
	s := followCISetup(t)
	pool := s.pool
	testdb.Exec(t, pool, "INSERT INTO searchdb_target(release,capture,built) VALUES ('a',true,true)")
	id := liveJob(t, pool, "writer")
	testdb.Exec(t, pool, "SELECT searchdb_mark(ARRAY[$1]::bigint[],false)", id)
	writer := newFakeSearchDB(t, loaded(0))
	writer.audit = inSync(t, pool)
	// claimAs appends the role to PGOPTIONS before opening the command's pool.
	t.Setenv("PGOPTIONS", os.Getenv("PGOPTIONS"))
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "a")
	testdb.Exec(t, pool, "UPDATE searchdb_rollout SET phase='promoting'")
	if code := runDrain(t, pool, writer); code != 0 || len(writer.calls) > 0 {
		t.Fatalf("writer ran during handoff: exit %d, calls %v", code, writer.calls)
	}
	testdb.Exec(t, pool, "UPDATE searchdb_rollout SET phase='canary'")
	if code := runDrain(t, pool, writer); code != 0 || !slices.Equal(writer.indexed, []int64{id}) {
		t.Fatalf("orphaned mark not drained: exit %d, calls %v", code, writer.calls)
	}
	if queued(t, pool, "search_outbox", id) || testdb.Count(t, pool, "SELECT count(*) FROM searchdb_dirty WHERE target='a'") != 0 ||
		!queued(t, pool, "searchdb_acked", id) {
		t.Fatal("writer failed to acknowledge its applied change")
	}
	s.pending(t, 1)
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "c")
	if code := runDrain(t, pool, s.fakeSearchDB); code != 0 || len(s.calls) > 0 {
		t.Fatalf("idle release: exit %d, calls %v", code, s.calls)
	}
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "b")
	if code := runDrain(t, pool, s.fakeSearchDB); code != 0 || !slices.Equal(s.indexed, []int64{id}) || s.position.Seq != 1 {
		t.Fatalf("standby: exit %d, index %+v", code, s.fakeIndex)
	}
	s.pending(t, 0)
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "invalid release")
	if code := runDrain(t, pool, s.fakeSearchDB); code != 1 {
		t.Fatalf("bad release accepted: %d", code)
	}
}

func TestFollowCIOldWriterCannotAcknowledge(t *testing.T) {
	s := followCISetup(t)
	pool := s.pool
	testdb.Exec(t, pool, "INSERT INTO searchdb_target(release,capture,built) VALUES ('a',true,true)")
	id := liveJob(t, pool, "handoff")
	enqueue(t, pool, id)
	writer := newFakeSearchDB(t, loaded(0))
	writer.audit = inSync(t, pool)
	t.Setenv("PGOPTIONS", os.Getenv("PGOPTIONS"))
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "a")
	writer.onCall = func(call string) {
		if call == "index" {
			if _, err := pool.Exec(t.Context(), "UPDATE searchdb_rollout SET writer='b',candidate='a',epoch=2"); err != nil {
				t.Error(err)
			}
		}
	}
	if code := runDrain(t, pool, writer); code != 1 || !slices.Equal(writer.indexed, []int64{id}) {
		t.Fatalf("old writer: exit %d, index %+v", code, writer.fakeIndex)
	}
	if !queued(t, pool, "search_outbox", id) || queued(t, pool, "searchdb_acked", id) ||
		testdb.Count(t, pool, "SELECT count(*) FROM searchdb_dirty WHERE job_id=$1", id) != 2 {
		t.Fatal("superseded writer acknowledged the job or cleared a mark")
	}
}

func TestFollowCIStopAfterStandbyPass(t *testing.T) {
	s := followCISetup(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// Cancel as soon as the audit begins. The handler may finish after
	// runRollout returns, so it must not use the test database.
	s.audit = func(auditRequest) []auditSearchDBDocument { return []auditSearchDBDocument{} }
	s.onCall = func(call string) {
		if call == "audit" {
			cancel()
		}
	}
	cfg := config.Settings{MeiliURL: s.url, MeiliKey: "test"}
	if code := runRollout(ctx, cfg, s.pool, "b", true, time.Minute, -1); code != 0 || !errors.Is(ctx.Err(), context.Canceled) || len(s.saves) != 1 {
		t.Fatalf("follow exit %d, context %v, saves %v", code, ctx.Err(), s.saves)
	}
	// The loop closed its advisory-lock connection before it returned.
	s.open(t)
	if code := runRollout(t.Context(), cfg, s.pool, "b", false, time.Minute, -1); code != 1 {
		t.Fatalf("second follower: exit %d", code)
	}
}

func TestFollowCIAuditResumesBothDirections(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	id := liveJob(t, s.pool, "absent")
	// The forward lookup misses a live job. A full reverse page contains
	// only orphans, so the index scan must resume at the next offset.
	var offsets []int64
	s.audit = func(q auditRequest) []auditSearchDBDocument {
		if q.Offset == nil {
			return []auditSearchDBDocument{}
		}
		offsets = append(offsets, *q.Offset)
		if *q.Offset != 0 {
			return []auditSearchDBDocument{}
		}
		page := make([]auditSearchDBDocument, auditPage)
		for i := range page {
			page[i].ID = id + 1 + int64(i)
		}
		return page
	}
	if err := f.audit(t.Context(), time.Time{}, 1); err != nil {
		t.Fatal(err)
	}
	target := s.target(t)
	if target.AuditPasses != 0 || !target.AuditIDsDone || target.AuditIndexDone || target.AuditOffset != auditPage ||
		target.AuditFound != auditPage+1 {
		t.Fatalf("saved page: %+v", target)
	}
	f.close()
	f = s.open(t)
	if err := f.audit(t.Context(), time.Time{}, 1); err != nil {
		t.Fatal(err)
	}
	target = s.target(t)
	if target.AuditPasses != 1 || target.AuditLastFound != auditPage+1 || target.AuditOffset != 0 ||
		!slices.Equal(offsets, []int64{0, auditPage}) {
		t.Fatalf("resumed audit %+v offsets %v", target, offsets)
	}
	s.pending(t, auditPage+1)
	s.audit = inSync(t, s.pool)
	target = s.step(t, f)
	if target.AuditPasses != 2 || target.AuditLastFound != 0 || !slices.Equal(s.indexed, []int64{id}) || len(s.removed) != auditPage {
		t.Fatalf("unrepaired page: %+v indexed %v removed %d", target, s.indexed, len(s.removed))
	}
	s.pending(t, 0)
}

func TestFollowCIAuditFollowsWriterTimeCrossings(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	setFor(t, &unseenWindows, search.UnseenWindows{"test": time.Hour})
	id := liveJob(t, s.pool, "aged")
	now := time.Now().UTC()
	testdb.Exec(t, s.pool, "UPDATE job_activity SET last_seen_at=$2 WHERE job_id=$1", id, now.Add(-90*time.Minute))
	testdb.Exec(t, s.pool, "INSERT INTO marker_pass_cursors(pass,after_company) VALUES ($1,$2)", timeCrossingsPass, now.Add(-time.Hour).Format(time.RFC3339Nano))
	target := s.step(t, f)
	if target.AuditLastFound != 0 {
		t.Fatalf("retired job before the writer's pass: %+v", target)
	}
	s.pending(t, 0)
	testdb.Exec(t, s.pool, "UPDATE marker_pass_cursors SET after_company=$2 WHERE pass=$1", timeCrossingsPass, now.Format(time.RFC3339Nano))
	target = s.step(t, f)
	if target.AuditLastFound != 1 {
		t.Fatalf("missed expired job: %+v", target)
	}
	s.pending(t, 1)
}

func TestFollowCIDamagedRows(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	pool := s.pool
	open, closed, good := liveJob(t, pool, "damaged-open"), liveJob(t, pool, "damaged-closed"), liveJob(t, pool, "good")
	testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
	acknowledged(t, pool, open, closed, good)
	damage(t, pool, "XX001", open, closed)
	target := s.step(t, f)
	if !slices.Equal(s.closed, []int64{closed}) || !slices.Equal(s.indexed, []int64{good}) || target.AttestedSeq != 3 {
		t.Fatalf("damage not isolated: %+v index %+v", target, s.fakeIndex)
	}
	s.pending(t, 0)
	// A damaged posting must still be removable if it later becomes private.
	testdb.Exec(t, pool, "UPDATE jobs SET is_private=true WHERE id=$1", open)
	s.step(t, f)
	if !slices.Equal(s.removed, []int64{open}) {
		t.Fatalf("private, damaged job not removed: %v", s.removed)
	}
}

func TestFollowCIRefusedWritesStayPending(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	id := liveJob(t, s.pool, "retry")
	enqueue(t, s.pool, id)
	s.refuse = func(call string, _ []int64) int {
		if call == "index" {
			return http.StatusConflict
		}
		return 0
	}
	if _, err := f.round(t.Context(), rollout.State{Epoch: 1}); err == nil || len(s.saves) > 0 {
		t.Fatalf("rejected fence treated as a bad job: %v", err)
	}
	s.pending(t, 1)
	s.refuse = nil
	// Another mark during delivery must survive clearing the old revision.
	s.onCall = func(call string) {
		if call == "index" {
			if _, err := s.pool.Exec(t.Context(), "SELECT searchdb_mark(ARRAY[$1]::bigint[], false)", id); err != nil {
				t.Error(err)
			}
		}
	}
	target := s.step(t, f)
	if target.AttestedEpoch != 1 || target.Error != "" || testdb.Count(t, s.pool, "SELECT count(*) FROM searchdb_dirty WHERE first_revision>$1", target.AttestedRevision) != 1 {
		t.Fatalf("late revision was cleared or blocked the boundary: %+v", target)
	}
	s.onCall = nil
	s.step(t, f)
	s.pending(t, 0)
	if !slices.Equal(s.indexed, []int64{id, id}) {
		t.Fatalf("delivery counts %v", s.indexed)
	}
}

func TestFollowCINoProofNoAttestation(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	ctx := t.Context()
	state := rollout.State{Epoch: 1}
	s.caps.Instance = ""
	if _, err := f.round(ctx, state); err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatalf("missing process identity: %v", err)
	}
	s.caps.Instance = "restored"
	id := liveJob(t, s.pool, "verify")
	testdb.Exec(t, s.pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", id)
	s.audit = func(auditRequest) []auditSearchDBDocument { return nil }
	if _, err := f.round(ctx, state); err == nil || !strings.Contains(err.Error(), "missing SearchDB audit results") {
		t.Fatalf("missing verification: %v", err)
	}
	if !queued(t, s.pool, "searchdb_visibility", id) || len(s.saves) != 0 {
		t.Fatal("missing audit results cleared visibility event")
	}
	s.audit = inSync(t, s.pool)
	s.refuse = func(call string, _ []int64) int {
		if call == "save" {
			return http.StatusConflict
		}
		return 0
	}
	if _, err := f.round(ctx, state); err == nil || s.target(t).AttestedEpoch != 0 || !s.position.Guarded {
		t.Fatalf("rejected checkpoint attested: %v", err)
	}
	s.refuse = nil
	if target := s.step(t, f); target.AttestedEpoch != 1 || target.Error != "" || s.position.Guarded {
		t.Fatalf("checkpoint retry: %+v", target)
	}
}
