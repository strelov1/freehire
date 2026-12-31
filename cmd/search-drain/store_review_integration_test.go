//go:build integration

package main

import (
	"fmt"
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

func TestSettledClaimsReleaseRolloutMarks(t *testing.T) {
	pool := testdb.Pool(t)
	testdb.Exec(t, pool, "INSERT INTO searchdb_rollout(writer, epoch) VALUES ('a', 1)")
	testdb.Exec(t, pool, "INSERT INTO searchdb_target(release, capture) VALUES ('a', true)")
	acknowledged(t, pool)
	recovery := openRecovery(t, pool, newFakeSearchDB(t, loaded(0)))
	recovery.role = writerRole{release: "a", epoch: 1}
	index, remove := newDBStore(pool), newDeletionStore(pool)
	index.recovery, remove.recovery = recovery, recovery
	for i := range 4 {
		enqueue(t, pool, liveJob(t, pool, fmt.Sprintf("marked-%d", i)))
		testdb.Exec(t, pool, "INSERT INTO search_delete_outbox(job_id) VALUES ($1)", 10000+i)
	}
	for _, tc := range []struct {
		name  string
		store searchdrain.DeletionStore
		marks *claimedMarks
	}{
		{"index", index, &index.marks},
		{"remove", remove, &remove.marks},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			for range 2 {
				entries, err := tc.store.Claim(ctx, 2, 180)
				if err != nil || len(entries) != 2 || len(*tc.marks) != 2 {
					t.Fatalf("claimed %v, marks %v, error %v", entries, *tc.marks, err)
				}
				if tc.store == index {
					if err := pool.QueryRow(ctx, "SELECT updated_at FROM jobs WHERE id=$1", entries[0].JobID).Scan(&entries[0].JobUpdatedAt); err != nil {
						t.Fatal(err)
					}
				}
				if err := tc.store.Complete(ctx, entries[:1]); err != nil {
					t.Fatal(err)
				}
				if _, ok := (*tc.marks)[entries[1].OutboxID]; !ok || len(*tc.marks) != 1 {
					t.Fatalf("marks after completing one entry: %v", *tc.marks)
				}
				if _, err := tc.store.Fail(ctx, entries[1].OutboxID, "rejected", 1); err != nil {
					t.Fatal(err)
				}
				if len(*tc.marks) != 0 {
					t.Fatalf("settled marks retained: %v", *tc.marks)
				}
			}
		})
	}
}
