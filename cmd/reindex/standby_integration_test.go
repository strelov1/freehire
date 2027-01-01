//go:build integration

package main

import (
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// An engine that serves the new index is not enough: the follower starts from
// the gateway's record, so a build without one has failed.
func TestIntegration_StandbyBuildMustBeRecorded(t *testing.T) {
	pool := testdb.Pool(t)
	testdb.Exec(t, pool, "INSERT INTO searchdb_target (release) VALUES ('b')")
	const route = "http://gateway.test/r/b"
	if err := standbyRecorded(t.Context(), pool, route); err == nil {
		t.Fatal("an unrecorded build passed")
	}
	testdb.Exec(t, pool, "UPDATE searchdb_target SET built=true")
	if err := standbyRecorded(t.Context(), pool, route); err != nil {
		t.Fatalf("a recorded build: %v", err)
	}
}
