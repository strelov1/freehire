//go:build integration

package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The edit of the search engines runs beside the marker passes. On an empty database every pass
// succeeds, so the exit code is the edit's alone.
func TestDedupOnlyExitCarriesTheFreshClassEdit(t *testing.T) {
	q := db.New(testdb.Pool(t))

	for _, tt := range []struct {
		name string
		err  error
		want int
	}{
		{"edited", nil, 0},
		{"the engine refused it", errors.New("search: task 7 failed: invalid filter"), 1},
	} {
		if got := dedupOnlyExit(context.Background(), q, 1, func(context.Context) error { return tt.err }); got != tt.want {
			t.Errorf("%s: exit code = %d, want %d", tt.name, got, tt.want)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	stillQueued := func(ctx context.Context) error {
		<-ctx.Done()
		return fmt.Errorf("search: await task 7: %w", ctx.Err())
	}
	if got := dedupOnlyExit(ctx, q, 1, stillQueued); got != 0 {
		t.Errorf("exit code = %d, want 0 when the run's budget ended before the engine got to the edit", got)
	}
}
