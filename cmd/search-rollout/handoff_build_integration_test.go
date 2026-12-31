//go:build integration

package main

import (
	"net/http"
	"testing"

	"github.com/strelov1/freehire/internal/search/rollout"
)

func TestHandoffBlocksStandbyBuildsButAllowsCatchup(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Promoting, true)
	r.exec("UPDATE searchdb_target SET built=true, builds=4, attested_epoch=$1 WHERE release='b'", writeCIEpoch)
	r.want(r.send("POST", writeCICreate, `{"uid":"jobs_rebuild"}`), http.StatusConflict, "ownership is changing")
	r.want(r.send("POST", writeCIPublish, "{}"), http.StatusConflict, "ownership is changing")
	r.want(r.send("POST", writeCISwap, writeCIPair("jobs")), http.StatusConflict, "ownership is changing")
	if calls := r.b.sent(""); len(calls) != 0 {
		t.Fatalf("build reached standby during promotion: %v", calls)
	}
	r.wantTrue("built AND builds=4 AND attested_epoch=(SELECT epoch FROM searchdb_rollout) FROM searchdb_target WHERE release='b'")

	token := writeCIToken(rollout.EpochToken(writeCIEpoch) | 41)
	r.want(r.send("POST", "/r/b"+writeCIDocuments, writeCIDocs(1), rollout.FenceHeader, token), http.StatusAccepted, "taskUid")
	r.want(r.send("PUT", "/r/b/indexes/jobs/drain-position", "{}", rollout.FenceHeader, token), http.StatusAccepted, "taskUid")
}
