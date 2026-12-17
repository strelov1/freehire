//go:build integration

// Integration tests for a provider's shard count CHANGING while the scheduler runs. Both
// failures here are interleavings, so each test makes the interleaving happen on purpose:
// the operator's write lands between two steps of a tick, or between a claim and the reap
// that follows it.
package ingestsched

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/modroot"
)

// afterEligible runs a hook right after a tick has read its settings: the window in which
// those settings are a snapshot of something the operator is about to change.
type afterEligible struct {
	*QueriesRepository
	hook func()
}

func (r afterEligible) Eligible(ctx context.Context) ([]Settings, error) {
	got, err := r.QueriesRepository.Eligible(ctx)
	r.hook()
	return got, err
}

// shadowTick runs one tick in shadow mode, which still reconciles run state but claims and
// launches nothing, so the test sees what the reconcile alone did.
func shadowTick(t *testing.T, repo Repository) {
	t.Helper()
	got, err := Scheduler{Repo: repo, Launcher: &fakeLauncher{}, Cap: 10, Grace: time.Minute}.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if len(got.Failed) != 0 {
		t.Fatalf("Tick failed providers: %v", got.Failed)
	}
}

// operator commits the statements as ONE transaction, the way an operator's psql session
// does, so a reader sees all of them or none.
func operator(t *testing.T, pool *pgxpool.Pool, statements ...string) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

// claimedShards reads a row's stamp: nil while the row is unclaimed.
func claimedShards(t *testing.T, pool *pgxpool.Pool, provider string, shard int) *int32 {
	t.Helper()
	var n *int32
	err := pool.QueryRow(context.Background(),
		`SELECT claimed_shards FROM ingest_run_state WHERE provider = $1 AND shard = $2`,
		provider, shard).Scan(&n)
	if err != nil {
		t.Fatalf("read claimed_shards of %s/%d: %v", provider, shard, err)
	}
	return n
}

// An operator raises instahyre from 1 shard to 3 and, in the SAME transaction, seeds rows 2
// and 3 four hours apart. A tick that read its settings just before that commit still holds
// one shard. It must not take rows 2 and 3 for surplus: the next tick would recreate them
// through EnsureRunStateShards, due at once, and the stagger, which is what keeps three
// buckets off one throttled search, would be gone for good.
func TestAStaleSnapshotDoesNotDropRowsTheScheduleNowWants(t *testing.T) {
	repo, pool := newRepo(t)
	ctx := context.Background()
	addBoard(t, pool, "instahyre", "small")

	// The state before the operator acts: one shard, the provider on the defaults.
	if _, err := repo.Reconcile(ctx, []string{"instahyre"}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	// Far enough ahead that neither row is ever due, four hours apart.
	second := time.Date(2099, 1, 1, 4, 0, 0, 0, time.UTC)
	third := time.Date(2099, 1, 1, 8, 0, 0, 0, time.UTC)

	shadowTick(t, afterEligible{repo, func() {
		operator(t, pool,
			`INSERT INTO ingest_schedule (provider, shards) VALUES ('instahyre', 3)`,
			`INSERT INTO ingest_run_state (provider, shard, next_due_at) VALUES
			   ('instahyre', 2, '2099-01-01T04:00:00Z'), ('instahyre', 3, '2099-01-01T08:00:00Z')`)
	}})

	if got := shardsInState(t, pool, "instahyre"); len(got) != 3 {
		t.Fatalf("shards = %v, want 1..3: the tick deleted rows the schedule wants", got)
	}
	if got := dueAt(t, pool, "instahyre", 2); !got.Equal(second) {
		t.Errorf("shard 2 due %v, want the seeded %v", got, second)
	}
	if got := dueAt(t, pool, "instahyre", 3); !got.Equal(third) {
		t.Errorf("shard 3 due %v, want the seeded %v", got, third)
	}
}

// The mirror image. An operator lowers a provider from 3 shards to 1 and drops rows 2 and 3
// in the same transaction. A tick that still holds 3 must not recreate them: they would be
// due at once, and the claim that follows in the same tick would launch one as `--shard=2/3`
// for a provider the schedule now says is crawled whole.
func TestAStaleHigherCountDoesNotRecreateDroppedRows(t *testing.T) {
	repo, pool := newRepo(t)
	ctx := context.Background()
	addBoard(t, pool, "instahyre", "small")
	setShards(t, pool, "instahyre", 3)
	if _, err := repo.Reconcile(ctx, []string{"instahyre"}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if got := shardsInState(t, pool, "instahyre"); len(got) != 3 {
		t.Fatalf("setup: shards = %v, want 1..3", got)
	}

	shadowTick(t, afterEligible{repo, func() {
		operator(t, pool,
			`UPDATE ingest_schedule SET shards = 1 WHERE provider = 'instahyre'`,
			`DELETE FROM ingest_run_state WHERE provider = 'instahyre' AND shard > 1`)
	}})

	if got := shardsInState(t, pool, "instahyre"); len(got) != 1 {
		t.Errorf("shards = %v, want [1]: the tick recreated rows the schedule dropped", got)
	}
}

// A run launched while its provider had ONE shard is the unit `freehire-ingest-run-<p>.service`.
// When the count changes, the reaper must keep asking about THAT unit. Asked about
// `freehire-ingest-run-<p>-1.service`, systemd answers "not found", Finished reads that as a
// run that ended cleanly, and the claim is released while the crawl still runs. So the count a
// run was claimed with is stored with the claim, and the pool the run is counted in follows it.
func TestARunKeepsTheShardCountItWasClaimedWith(t *testing.T) {
	for _, tc := range []struct {
		name       string
		from, to   int
		claimHeavy bool
	}{
		{"raised while a whole-provider run is in flight", 1, 3, false},
		{"lowered while a shard of three is in flight", 3, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, pool := newRepo(t)
			ctx := context.Background()
			addBoard(t, pool, "paylocity", "acme")
			manage(t, pool, "paylocity")
			setShards(t, pool, "paylocity", tc.from)
			if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
				t.Fatalf("Reconcile: %v", err)
			}
			// Only shard 1 is due, so it is the one the claim takes.
			if _, err := pool.Exec(ctx, `UPDATE ingest_run_state SET next_due_at = now() + interval '1 hour'
			                              WHERE provider = 'paylocity' AND shard > 1`); err != nil {
				t.Fatalf("defer the other shards: %v", err)
			}

			claimed, err := repo.Claim(ctx, tc.claimHeavy, 1, time.Minute)
			if err != nil || len(claimed) != 1 {
				t.Fatalf("Claim = %v, %v; want one run", claimed, err)
			}
			if claimed[0].Shards != tc.from {
				t.Fatalf("claimed with Shards = %d, want %d", claimed[0].Shards, tc.from)
			}
			launcher := SystemdLauncher{}
			launchedUnit := launcher.unitName(claimed[0])

			// The operator changes the count while the run is in flight, and a tick reconciles it.
			setShards(t, pool, "paylocity", tc.to)
			if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
				t.Fatalf("Reconcile after the change: %v", err)
			}
			if got := shardsInState(t, pool, "paylocity"); len(got) != tc.to {
				t.Fatalf("rows after the change = %v, want %d of them", got, tc.to)
			}

			inClaimPool, err := repo.InFlightRuns(ctx, tc.claimHeavy)
			if err != nil {
				t.Fatalf("InFlightRuns: %v", err)
			}
			if len(inClaimPool) != 1 {
				t.Fatalf("in-flight in the pool it was claimed from = %v, want the one run", inClaimPool)
			}
			if got := inClaimPool[0].Shards; got != tc.from {
				t.Errorf("in-flight Shards = %d, want %d, the count it was launched with", got, tc.from)
			}
			if got := launcher.unitName(inClaimPool[0]); got != launchedUnit {
				t.Errorf("the reaper asks about %q, but the run was launched as %q", got, launchedUnit)
			}
			// And not in the other pool, whatever the row count says now.
			if other, err := repo.InFlightRuns(ctx, !tc.claimHeavy); err != nil || len(other) != 0 {
				t.Errorf("in-flight in the other pool = %v (%v), want none", other, err)
			}
		})
	}
}

// A claim stamps the count and the finish clears it, so the number never outlives the run it
// describes.
func TestTheClaimedShardCountIsStampedAtClaimAndClearedAtFinish(t *testing.T) {
	repo, pool := newRepo(t)
	ctx := context.Background()
	addBoard(t, pool, "paylocity", "acme")
	manage(t, pool, "paylocity")
	setShards(t, pool, "paylocity", 4)
	if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	claimed, err := repo.Claim(ctx, true, 1, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("Claim = %v, %v; want one run", claimed, err)
	}
	shard := claimed[0].Shard
	if n := claimedShards(t, pool, "paylocity", shard); n == nil || *n != 4 {
		t.Fatalf("claimed_shards = %v after the claim, want 4", n)
	}
	if err := repo.RecordFinish(ctx, "paylocity", shard, 0, ""); err != nil {
		t.Fatalf("RecordFinish: %v", err)
	}
	if n := claimedShards(t, pool, "paylocity", shard); n != nil {
		t.Errorf("claimed_shards = %d after the finish, want NULL", *n)
	}
}

// A claim made by a binary that predates the column has no recorded count. The in-flight
// read must still return the run, with the row count the reaper always used, rather than
// failing: a failed read stops the reap, the reap comes before the claim, and the scheduler
// would stand still until somebody cleared the row by hand.
func TestAClaimWithoutARecordedCountFallsBackToTheRowCount(t *testing.T) {
	repo, pool := newRepo(t)
	ctx := context.Background()
	addBoard(t, pool, "paylocity", "acme")
	manage(t, pool, "paylocity")
	setShards(t, pool, "paylocity", 3)
	if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if _, err := repo.Claim(ctx, true, 1, time.Minute); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ingest_run_state SET claimed_shards = NULL`); err != nil {
		t.Fatalf("clear the count: %v", err)
	}

	got, err := repo.InFlightRuns(ctx, true)
	if err != nil || len(got) != 1 {
		t.Fatalf("InFlightRuns = %v, %v; want the one claimed run", got, err)
	}
	if got[0].Shards != 3 {
		t.Errorf("Shards = %d, want the row count 3", got[0].Shards)
	}
}

// The migration backfills the runs claimed at the moment it is applied, with the row count
// the reaper has been using for them, and applying it again must not overwrite a count a
// claim has since recorded. The file is run against rows in the state the table is in when
// the migration meets a live scheduler.
func TestTheMigrationBackfillsClaimedRunsOnly(t *testing.T) {
	_, pool := newRepo(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `INSERT INTO ingest_run_state (provider, shard, next_due_at, claimed_at, claimed_shards) VALUES
	    ('paylocity', 1, now(), now(), NULL),  -- claimed before the column existed: backfilled
	    ('paylocity', 2, now(), NULL, NULL),   -- unclaimed: left alone
	    ('paylocity', 3, now(), NULL, NULL),
	    ('workday',   1, now(), now(), 6)      -- already recorded by a claim: kept`); err != nil {
		t.Fatalf("seed: %v", err)
	}

	root, err := modroot.Find()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(root, "migrations", "0349_ingest_run_state_claimed_shards.sql")) //nolint:gosec // a fixed path under the module root
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(body)); err != nil {
		t.Fatalf("apply the migration again: %v", err)
	}

	if n := claimedShards(t, pool, "paylocity", 1); n == nil || *n != 3 {
		t.Errorf("claimed run backfilled with %v, want the row count 3", n)
	}
	if n := claimedShards(t, pool, "paylocity", 2); n != nil {
		t.Errorf("unclaimed row got claimed_shards = %d, want NULL", *n)
	}
	if n := claimedShards(t, pool, "workday", 1); n == nil || *n != 6 {
		t.Errorf("a recorded count became %v, want 6 untouched", n)
	}
}
