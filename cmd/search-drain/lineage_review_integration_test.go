//go:build integration

package main

import (
	"errors"
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestFollowStaleStateCheckPreservesNewBuild(t *testing.T) {
	s := followCISetup(t)
	f := s.open(t)
	old := s.target(t)
	// The gateway finishes rebuilding on the new state while the follower
	// is asking the engine which state it serves.
	s.caps.State.ID = "replacement"
	testdb.Exec(t, s.pool, "UPDATE searchdb_target SET builds=builds+2, state_id=$1 WHERE release='b'", s.caps.State.ID)
	if err := f.sameState(t.Context(), old, s.caps); !errors.Is(err, errStandbyChanged) {
		t.Fatalf("stale round should retry with the new record, got %v", err)
	}
	if got := s.target(t); !got.Built || got.Builds != old.Builds+2 {
		t.Fatalf("lost the replacement build: %+v", got)
	}
	if got := s.step(t, f); got.AttestedEpoch != 1 {
		t.Fatalf("did not resume following the new build: %+v", got)
	}
}
