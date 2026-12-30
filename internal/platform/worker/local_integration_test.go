//go:build integration

package worker

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The setting reaches the query and is gone from the connection after a commit.
func TestWithLocal_SetsForOneTransaction(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	write := func(ctx context.Context, q *db.Queries) (int64, error) { return q.FillJobViewCounts(ctx) }

	if _, err := WithLocal(ctx, pool, "transaction_read_only = on", write); err == nil {
		t.Error("a write went through under transaction_read_only")
	}
	if _, err := WithLocal(ctx, pool, "work_mem = '7777kB'", write); err != nil {
		t.Errorf("a write under work_mem: %v", err)
	}
	var workMem string
	if err := pool.QueryRow(ctx, "SHOW work_mem").Scan(&workMem); err != nil || workMem == "7777kB" {
		t.Errorf("work_mem after the transaction = %q (%v), want the server's own", workMem, err)
	}
	if _, err := WithLocal(ctx, pool, "no_such_setting = 1", write); err == nil {
		t.Error("a setting Postgres does not know returned no error")
	}
}
