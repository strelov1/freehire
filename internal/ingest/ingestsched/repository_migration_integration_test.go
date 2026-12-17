//go:build integration

// Integration tests for the files an operator runs by hand around migration 0349: the
// migration itself, met by a scheduler that is already running, and its rollback. Each is run
// whole from disk, the way psql runs it, against rows in the state a live scheduler leaves.
package ingestsched

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/strelov1/freehire/internal/platform/modroot"
)

// repoFile reads a file of the repository, the way the operator runs it: whole, from disk.
func repoFile(t *testing.T, elem ...string) string {
	t.Helper()
	root, err := modroot.Find()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(append([]string{root}, elem...)...)) //nolint:gosec // a fixed path under the module root
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// The migration backfills the runs claimed at the moment it is applied, but only where the
// rows are what the schedule asks for, 1..n for its n (the default 1 without an override
// row). Rows a sweep or a resize left behind are not what the run was launched with, and a
// stamp would pin that count where the recount follows the rows back once they are rebuilt.
// Applying it again must not overwrite a count a claim has since recorded. The file is run
// against rows in the state the table is in when the migration meets a live scheduler.
func TestTheMigrationBackfillsOnlyClaimsOnTheScheduledLayout(t *testing.T) {
	_, pool := newRepo(t)
	ctx := context.Background()

	for provider, shards := range map[string]int{"paylocity": 3, "lever": 3, "ashby": 2} {
		setShards(t, pool, provider, shards)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ingest_run_state (provider, shard, next_due_at, claimed_at, claimed_shards) VALUES
	    ('paylocity', 1, now(), now(), NULL),  -- rows as scheduled: backfilled
	    ('paylocity', 2, now(), NULL, NULL),   -- unclaimed: left alone
	    ('paylocity', 3, now(), NULL, NULL),
	    ('lever',     1, now(), now(), NULL),  -- the three scheduled rows were swept down to this one
	    ('ashby',     1, now(), now(), NULL),  -- rows 1 and 3 for a count of 2: a gap
	    ('ashby',     3, now(), NULL, NULL),
	    ('workday',   1, now(), now(), 6)      -- already recorded by a claim: kept`); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, err := pool.Exec(ctx, repoFile(t, "migrations", "0349_ingest_run_state_claimed_shards.sql")); err != nil {
		t.Fatalf("apply the migration again: %v", err)
	}

	for _, tc := range []struct {
		provider string
		shard    int
		want     int32 // 0 for a row that stays without a count
	}{
		{"paylocity", 1, 3},
		{"paylocity", 2, 0},
		{"lever", 1, 0},
		{"ashby", 1, 0},
		{"workday", 1, 6},
	} {
		var got int32 // 0 stands for NULL
		if n := claimedShards(t, pool, tc.provider, tc.shard); n != nil {
			got = *n
		}
		if got != tc.want {
			t.Errorf("%s/%d has claimed_shards %d, want %d (0 is NULL)", tc.provider, tc.shard, got, tc.want)
		}
	}
}

// The rollback drops the stamps, after which the previous scheduler recounts a provider's rows
// on every read. Its first reconcile builds the rows for the count in ingest_schedule, so it
// must refuse while a claimed run was launched under any other count: the recount would name
// the wrong unit and the claim would be released while the crawl runs. That holds before the
// rows have caught up with an edit as much as after, and a provider whose override row is gone
// is on the default count. It also drops the idle rows of a provider it does not track, a
// disabled one or one with no live board, which leaves no count that names a sharded run, and
// the rows it finds may be few already (a provider swept while disabled and enabled again).
// It takes `--shard=i/n` from the row count too, so it refuses a gap in a provider's rows, with
// or without a claim: a count lowered while its last shard ran leaves rows 1 and 3 for a tick.
// A refusal changes nothing.
func TestTheRollbackRefusesWhileARunWasLaunchedUnderAnotherCount(t *testing.T) {
	const (
		disable = `UPDATE ingest_schedule SET enabled = false, disabled_reason = 'test' WHERE provider = 'paylocity'`
		retire  = `UPDATE boards SET status = 'retired' WHERE provider = 'paylocity'`
		// Shards 1 and 3 ended and the sweep dropped their idle rows; shard 2 still runs.
		swept = `UPDATE ingest_run_state SET claimed_at = NULL, claimed_shards = NULL WHERE provider = 'paylocity' AND shard <> 2;
		    DELETE FROM ingest_run_state WHERE provider = 'paylocity' AND shard <> 2`
		// Every run ended and the idle row of shard 2 went, but shard 3's row is still there:
		// nothing is claimed, and the rows are 1 and 3.
		gap = `UPDATE ingest_run_state SET claimed_at = NULL, claimed_shards = NULL WHERE provider = 'paylocity';
		    DELETE FROM ingest_run_state WHERE provider = 'paylocity' AND shard = 2`
	)
	for _, tc := range []struct {
		name      string
		from, to  int    // to is 0 when the provider's override row is removed
		after     string // SQL run once the schedule says "to"
		reconcile bool
		refuses   bool
	}{
		{"nothing changed", 1, 1, "", false, false},
		{"override row removed, run on the default count", 1, 0, "", false, false},
		{"provider disabled while its shards run", 3, 3, disable, false, true},
		{"provider disabled while its whole-provider run goes", 1, 1, disable, false, false},
		{"last live board retired while its shards run", 3, 3, retire, false, true},
		{"rows swept while the provider was disabled, enabled again", 3, 3, swept, false, true},
		{"lowered while shard 3 ran, its surplus row not dropped yet", 3, 1, gap, false, true},
		{"lowered, rows still as they were", 3, 1, "", false, true},
		{"raised, rows not created yet", 1, 3, "", false, true},
		{"raised, rows created", 1, 3, "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, pool := managedPaylocity(t, tc.from)
			ctx := context.Background()
			// The test database is built without the runner, which keeps this table.
			if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY);
			    INSERT INTO schema_migrations VALUES ('0349_ingest_run_state_claimed_shards.sql')`); err != nil {
				t.Fatalf("record the migration: %v", err)
			}
			if got := launchable(t, repo); len(got) != tc.from {
				t.Fatalf("setup: started %v, want all %d shards", got, tc.from)
			}
			if tc.to == 0 {
				if _, err := pool.Exec(ctx, `DELETE FROM ingest_schedule WHERE provider = 'paylocity'`); err != nil {
					t.Fatalf("remove the override row: %v", err)
				}
			} else {
				setShards(t, pool, "paylocity", tc.to)
			}
			if tc.after != "" {
				if _, err := pool.Exec(ctx, tc.after); err != nil {
					t.Fatalf("%s: %v", tc.after, err)
				}
			}
			if tc.reconcile {
				if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
					t.Fatalf("Reconcile: %v", err)
				}
			}

			_, err := pool.Exec(ctx, repoFile(t, "deploy", "rollback", "0349_ingest_run_state_claimed_shards.down.sql"))
			if refused := err != nil; refused != tc.refuses {
				t.Fatalf("rollback error = %v, want a refusal: %v", err, tc.refuses)
			}
			var column, recorded bool
			if err := pool.QueryRow(ctx, `SELECT
			    EXISTS (SELECT 1 FROM information_schema.columns
			             WHERE table_name = 'ingest_run_state' AND column_name = 'claimed_shards'),
			    EXISTS (SELECT 1 FROM schema_migrations WHERE version = '0349_ingest_run_state_claimed_shards.sql')`,
			).Scan(&column, &recorded); err != nil {
				t.Fatal(err)
			}
			if column != tc.refuses || recorded != tc.refuses {
				t.Errorf("after the rollback the column exists = %v and the migration is recorded = %v, want both %v",
					column, recorded, tc.refuses)
			}
		})
	}
}
