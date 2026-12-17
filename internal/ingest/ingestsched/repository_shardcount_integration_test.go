//go:build integration

// Integration tests for a provider's shard count CHANGING while the scheduler runs. Every
// failure here is an interleaving, so each test makes the interleaving happen on purpose:
// the operator's write lands between two steps of a tick, or while a run of the provider is
// in flight.
package ingestsched

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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

// setDue moves the due time of the given shards to now plus offset.
func setDue(t *testing.T, pool *pgxpool.Pool, provider string, offset time.Duration, shards ...int) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`UPDATE ingest_run_state SET next_due_at = now() + make_interval(secs => $3)
		  WHERE provider = $1 AND shard = ANY($2)`, provider, shards, offset.Seconds())
	if err != nil {
		t.Fatalf("set the due time of %s %v: %v", provider, shards, err)
	}
}

// managedPaylocity is a repository holding one scheduler-managed paylocity board with run
// state for the given shard count.
func managedPaylocity(t *testing.T, shards int) (*QueriesRepository, *pgxpool.Pool) {
	t.Helper()
	repo, pool := newRepo(t)
	addBoard(t, pool, "paylocity", "acme")
	manage(t, pool, "paylocity")
	setShards(t, pool, "paylocity", shards)
	if _, err := repo.Reconcile(context.Background(), []string{"paylocity"}); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	return repo, pool
}

// launchable is what the scheduler would start now, from both pools, by preview and by
// claim. The two are written twice in SQL, so every state below checks they still agree.
func launchable(t *testing.T, repo *QueriesRepository) []Run {
	t.Helper()
	ctx := context.Background()
	var previewed, claimed []Run
	for _, heavy := range []bool{true, false} {
		got, err := repo.PreviewDue(ctx, heavy, 10, time.Minute)
		if err != nil {
			t.Fatalf("PreviewDue(heavy=%v): %v", heavy, err)
		}
		previewed = append(previewed, got...)
	}
	for _, heavy := range []bool{true, false} {
		got, err := repo.Claim(ctx, heavy, 10, time.Minute)
		if err != nil {
			t.Fatalf("Claim(heavy=%v): %v", heavy, err)
		}
		claimed = append(claimed, got...)
	}
	if len(previewed) != len(claimed) {
		t.Fatalf("preview saw %v, claim took %v", previewed, claimed)
	}
	return claimed
}

// wantStarted fails unless runs are exactly the given shards, each started as one shard of a
// provider of count shards.
func wantStarted(t *testing.T, runs []Run, count int, shards ...int) {
	t.Helper()
	var got []int
	for _, run := range runs {
		if run.Shards != count {
			t.Errorf("shard %d started as one of %d, want one of %d", run.Shard, run.Shards, count)
		}
		got = append(got, run.Shard)
	}
	slices.Sort(got)
	if !slices.Equal(got, shards) {
		t.Fatalf("started shards %v, want %v", got, shards)
	}
}

// loweredWhileShard3Runs is a paylocity of three shards after an operator lowered it to one
// while shard 3 was in flight and a reconcile ran. Shard 3 keeps its row because it is
// claimed, so the rows are [1 3] under a count of 1, and shard 1 is due.
func loweredWhileShard3Runs(t *testing.T) (*QueriesRepository, *pgxpool.Pool) {
	t.Helper()
	repo, pool := managedPaylocity(t, 3)

	// Shard 3 is the run in flight: the others are not due yet.
	setDue(t, pool, "paylocity", time.Hour, 1, 2)
	if got := launchable(t, repo); len(got) != 1 || got[0].Shard != 3 || got[0].Shards != 3 {
		t.Fatalf("setup: started %v, want shard 3 of 3", got)
	}

	// The count drops and shard 1 comes due.
	setShards(t, pool, "paylocity", 1)
	setDue(t, pool, "paylocity", -time.Minute, 1)
	if _, err := repo.Reconcile(context.Background(), []string{"paylocity"}); err != nil {
		t.Fatalf("Reconcile after the change: %v", err)
	}
	if got := shardsInState(t, pool, "paylocity"); !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("rows = %v, want [1 3]: the claimed shard keeps its row, the idle one goes", got)
	}
	return repo, pool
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
			repo, pool := managedPaylocity(t, tc.from)
			ctx := context.Background()
			// Only shard 1 is due, so it is the one the claim takes.
			setDue(t, pool, "paylocity", time.Hour, 2, 3)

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
	repo, pool := managedPaylocity(t, 4)
	ctx := context.Background()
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
	repo, pool := managedPaylocity(t, 3)
	ctx := context.Background()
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
	// And it is no reason to hold the provider's other shards back.
	if started := launchable(t, repo); len(started) != 2 {
		t.Errorf("started %v beside the legacy run, want the other two shards", started)
	}
}

// An operator lowers a provider from 3 shards to 1 while shard 3 is running. The row of a
// claimed shard is kept until its run ends, so for a while the provider has rows 1 and 3
// under a count of 1, and nothing of it may start: shard 1 would count the rows and run as
// `--shard=1/2`, leaving the companies of the missing shard uncrawled for a cadence, and
// shard 3's row, released and due, would start as `3/2`, which cmd/ingest rejects. Once the
// run has ended and a reconcile has dropped the row, shard 1 runs the whole provider.
func TestALoweredCountHoldsTheProviderBackUntilTheSurplusRunEnds(t *testing.T) {
	repo, pool := loweredWhileShard3Runs(t)
	ctx := context.Background()
	if got := launchable(t, repo); len(got) != 0 {
		t.Fatalf("started %v while shard 3 is still running under a count of 1", got)
	}

	// Shard 3's run ends and its row is due, but the row is retired: it must not start again.
	if err := repo.RecordFinish(ctx, "paylocity", 3, 0, ""); err != nil {
		t.Fatalf("RecordFinish: %v", err)
	}
	setDue(t, pool, "paylocity", -time.Minute, 3)
	if got := launchable(t, repo); len(got) != 0 {
		t.Fatalf("started %v before the retired row was dropped", got)
	}

	// The next reconcile drops the row, and the provider runs whole.
	if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
		t.Fatalf("Reconcile after the run ended: %v", err)
	}
	wantStarted(t, launchable(t, repo), 1, 1)
}

// The mirror: an operator raises a provider from 1 shard to 3 while its whole-provider run is
// in flight. The new shards are due at once, but the running crawl already holds their
// companies, so they wait for it, and start as shards 2 and 3 of 3 when it has ended.
func TestARaisedCountHoldsTheNewShardsBackUntilTheOldRunEnds(t *testing.T) {
	repo, pool := managedPaylocity(t, 1)
	ctx := context.Background()
	if got := launchable(t, repo); len(got) != 1 || got[0].Shard != 1 || got[0].Shards != 1 {
		t.Fatalf("setup: started %v, want the whole provider", got)
	}

	setShards(t, pool, "paylocity", 3)
	if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
		t.Fatalf("Reconcile after the change: %v", err)
	}
	if got := shardsInState(t, pool, "paylocity"); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("rows = %v, want [1 2 3]", got)
	}
	if got := launchable(t, repo); len(got) != 0 {
		t.Fatalf("started %v over the whole-provider run still in flight", got)
	}

	if err := repo.RecordFinish(ctx, "paylocity", 1, 0, ""); err != nil {
		t.Fatalf("RecordFinish: %v", err)
	}
	wantStarted(t, launchable(t, repo), 3, 2, 3)
}

// An operator lowers a provider to 1 shard while shard 3 runs, then changes the count again
// before the reconcile that would rebuild the rows. The rows are [1 3], which is no layout for
// the new count, and nothing may start on them: shard 1 would count two rows and run as `1/2`
// next to the shard 3 already in flight, and a released row 3 would start as `3/2`.
func TestACountChangedAgainBeforeTheReconcileHoldsTheRowsBack(t *testing.T) {
	for _, tc := range []struct {
		name    string
		runEnds bool
		count   int
	}{
		{"restored while the surplus run is still going", false, 3},
		{"set to 2 after the surplus run has ended", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, pool := loweredWhileShard3Runs(t)
			ctx := context.Background()
			if tc.runEnds {
				if err := repo.RecordFinish(ctx, "paylocity", 3, 0, ""); err != nil {
					t.Fatalf("RecordFinish: %v", err)
				}
			}

			setShards(t, pool, "paylocity", tc.count)
			if got := launchable(t, repo); len(got) != 0 {
				t.Fatalf("started %v on the rows [1 3] under a count of %d", got, tc.count)
			}

			if _, err := repo.Reconcile(ctx, []string{"paylocity"}); err != nil {
				t.Fatalf("Reconcile after the second change: %v", err)
			}
			wantStarted(t, launchable(t, repo), tc.count, 1, 2)
		})
	}
}

// A binary older than claimed_shards finishes a run without clearing its stamp, so a stamp can
// outlive its claim on an unclaimed row. It describes no run in flight and must not hold the
// provider back.
func TestAStampOnAnUnclaimedRowHoldsNothingBack(t *testing.T) {
	repo, pool := managedPaylocity(t, 3)
	if _, err := pool.Exec(context.Background(),
		`UPDATE ingest_run_state SET claimed_shards = 1 WHERE provider = 'paylocity' AND shard = 2`); err != nil {
		t.Fatalf("leave a stale stamp: %v", err)
	}
	if got := launchable(t, repo); len(got) != 3 {
		t.Fatalf("started %v, want all three due shards", got)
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

	if _, err := pool.Exec(ctx, repoFile(t, "migrations", "0349_ingest_run_state_claimed_shards.sql")); err != nil {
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

// The rollback drops the stamps, after which the previous scheduler recounts a provider's rows
// on every read. Its first reconcile builds the rows for the count in ingest_schedule, so it
// must refuse while a claimed run was launched under any other count: the recount would name
// the wrong unit and the claim would be released while the crawl runs. That holds before the
// rows have caught up with an edit as much as after, and a provider whose override row is gone
// is on the default count. It also drops the idle rows of a provider it does not track, a
// disabled one or one with no live board, which leaves no count that names a sharded run, and
// the rows it finds may be few already (a provider swept while disabled and enabled again).
// A refusal changes nothing.
func TestTheRollbackRefusesWhileARunWasLaunchedUnderAnotherCount(t *testing.T) {
	const (
		disable = `UPDATE ingest_schedule SET enabled = false, disabled_reason = 'test' WHERE provider = 'paylocity'`
		retire  = `UPDATE boards SET status = 'retired' WHERE provider = 'paylocity'`
		// Shards 1 and 3 ended and the sweep dropped their idle rows; shard 2 still runs.
		swept = `UPDATE ingest_run_state SET claimed_at = NULL, claimed_shards = NULL WHERE provider = 'paylocity' AND shard <> 2;
		    DELETE FROM ingest_run_state WHERE provider = 'paylocity' AND shard <> 2`
	)
	for _, tc := range []struct {
		name      string
		from, to  int // to is 0 when the provider's override row is removed
		untrack   string
		reconcile bool
		refuses   bool
	}{
		{"nothing changed", 1, 1, "", false, false},
		{"override row removed, run on the default count", 1, 0, "", false, false},
		{"provider disabled while its shards run", 3, 3, disable, false, true},
		{"provider disabled while its whole-provider run goes", 1, 1, disable, false, false},
		{"last live board retired while its shards run", 3, 3, retire, false, true},
		{"rows swept while the provider was disabled, enabled again", 3, 3, swept, false, true},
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
			if tc.untrack != "" {
				if _, err := pool.Exec(ctx, tc.untrack); err != nil {
					t.Fatalf("%s: %v", tc.untrack, err)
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
