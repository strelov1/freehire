package main

import (
	"context"

	"github.com/strelov1/freehire/internal/platform/worker"
)

// rerunOnStandbyConflict runs one best-effort measurement on the analytics standby and
// reruns it from the start when replay cancelled it for a recovery conflict, the way
// worker.RetryStandbyConflict reruns the rollups' statements. A measurement that needs a
// transaction must open it inside attempt: the cancelled statement aborts its transaction,
// so only a new one can succeed.
func rerunOnStandbyConflict(ctx context.Context, name string, attempt func() error) error {
	_, err := worker.RetryStandbyConflict(ctx, name, func() (struct{}, error) {
		return struct{}{}, attempt()
	})
	return err
}
