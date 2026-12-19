//go:build integration

package db

import (
	"context"
	"testing"
	"time"
)

// board_health's only index is its identity key (provider, lower(board), region). A lookup that
// matches board exactly but not lower(board) can use only the provider prefix of that key, so it
// reads every board of the provider to return one row: ~17k rows for the largest providers on prod,
// 6 ms a call over 25M calls of GetBoardCooldown (2026-12-18). This test pins that every per-board
// statement reads the one row it targets. It asserts rows, never time, and sets no planner setting.
const boardPlanBoards = 3000

func TestBoardHealthPerBoardStatementsReadOneRow(t *testing.T) {
	pool := startPostgres(t)
	truncateBoardHealth(t, pool)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `INSERT INTO board_health (provider, board, region)
		SELECT 'join', 'Board-' || b, '' FROM generate_series(1, $1) b`, boardPlanBoards); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE board_health`); err != nil {
		t.Fatalf("analyze: %v", err)
	}

	until := time.Now().Add(time.Hour)
	cases := []struct {
		name string
		sql  string
		args []any
	}{
		{"GetBoardCooldown", getBoardCooldown, []any{"join", "Board-10", ""}},
		{"SetBoardCooldown", setBoardCooldown, []any{"join", "Board-20", "", until, 0}},
		{"SetBoardQuietUntil", setBoardQuietUntil, []any{"join", "Board-30", "", until, 0}},
		{"DeleteBoardHealth", deleteBoardHealth, []any{"join", "Board-40", ""}},
		{"CountBoardHealthRegions", countBoardHealthRegions, []any{"join", "Board-50"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			read, plan := explainRowsRead(t, pool, "board_health", tc.sql, tc.args...)
			if read > 1 {
				t.Errorf("read %.0f board_health rows to reach one board, want 1; plan: %s", read, plan)
			}
		})
	}
}
