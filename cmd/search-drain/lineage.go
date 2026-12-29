package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// The follower trusts the standby only while it provably holds what was written
// to it. A restored copy of its state keeps the identity, and writes made to the
// copy carry its count past the recorded one, so both the state and the engine
// process are compared.

func (f *follower) capabilities(ctx context.Context) (rollout.Capabilities, error) {
	var caps rollout.Capabilities
	err := search.SearchDBRequest(ctx, f.route, f.key, http.MethodGet, "/capabilities", nil, &caps)
	return caps, err
}

var errStandbyChanged = errors.New("the standby's record changed while it was checked; trying again")

// sameState refuses to follow an engine that lost what it was recorded to hold.
// A restart that kept it all is noted before anything is written to the new
// process, so that later progress counts on it.
func (f *follower) sameState(ctx context.Context, target rollout.Target, caps rollout.Capabilities) error {
	switch {
	case caps.State.ID == "" || caps.Instance == "":
		return errors.New("the standby reports no state or process identity")
	case target.Lost(caps):
		f.boundary = nil
		tag, err := f.pool.Exec(ctx, "UPDATE searchdb_target SET "+rollout.ForgetBuilds+
			" WHERE release=$1 AND builds=$2 AND state_id=$3", f.release, target.Builds, target.StateID)
		if err == nil && tag.RowsAffected() == 0 {
			return errStandbyChanged
		}
		return errors.Join(errors.New("the standby's state was replaced or restored; start it empty and rebuild it"), err)
	}
	// Not if the record moved past what this process opened with while it was
	// asked: the next round judges it against that record.
	tag, err := f.pool.Exec(ctx, "UPDATE searchdb_target SET state_instance=$4 WHERE release=$1 AND builds=$2 AND state_id=$3 "+
		"AND (state_instance=$4 OR state_tasks<=$5)", f.release, target.Builds, caps.State.ID, caps.Instance, caps.State.Opened)
	if err == nil && tag.RowsAffected() == 0 && target.StateID != "" {
		err = errStandbyChanged
	}
	return err
}

// confirm records how far the standby's state has come, if the process the round
// began with still serves it. Another one has restarted meanwhile, perhaps from
// an older copy: nothing written since is proven, so it is delivered again.
func (f *follower) confirm(ctx context.Context, builds int64, seen rollout.Capabilities) (rollout.Capabilities, error) {
	caps, err := f.capabilities(ctx)
	if err != nil {
		return caps, err
	}
	if caps.Instance != seen.Instance || caps.State.ID != seen.State.ID {
		return caps, errors.New("the standby restarted while it was written to; delivering again")
	}
	_, err = f.pool.Exec(ctx, "UPDATE searchdb_target SET state_tasks=GREATEST(state_tasks, $4) WHERE release=$1 AND builds=$2 AND state_id=$3",
		f.release, builds, caps.State.ID, caps.State.Tasks)
	return caps, err
}
