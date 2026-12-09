//go:build integration

// Integration tests for the plan Store against a real Postgres: the consumption
// transaction is atomic and idempotent by reference, a day rollover resets nothing and
// needs nothing reset, a release gives back the day it took from, and a concurrent race
// never oversells an allowance. Run with: go test -tags=integration ./internal/ai/plan/
// Requires Docker (testcontainers spins up a throwaway Postgres with the migrations).
package plan

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func newStore(t *testing.T, cfg Config, now time.Time) (*Store, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.Pool(t)
	s := NewStore(db.New(pool), pool, cfg)
	s.now = func() time.Time { return now }
	return s, pool
}

func insertUser(t *testing.T, pool *pgxpool.Pool, email string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(&id); err != nil {
		t.Fatalf("insert user %s: %v", email, err)
	}
	return id
}

// makePro puts an account on the pro plan. It writes pro_until_granted, not pro_until: since
// migration 0135 the plan column is derived from three sources and assigning it fails.
//
// The granted source is the right one here rather than a convenient one. These tests are
// about what a plan ALLOWS, and no payment provider is involved in any of them — granted is
// exactly "pro without a provider". Seeding a provider's column would tie a test about
// allowances to a subscription that does not exist.
func makePro(t *testing.T, pool *pgxpool.Pool, userID int64, until time.Time) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE users SET pro_until_granted = $2 WHERE id = $1`, userID, until); err != nil {
		t.Fatalf("make pro: %v", err)
	}
}

// subscribedUntil is far enough past every fixed test clock in this package that a
// subscriber stays one for the whole test, whatever the store's now() is set to.
var subscribedUntil = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)

// insertSubscriber inserts a user on the pro plan. The ledger's mechanism is exercised on
// a subscriber because a free account is refused before any allowance is read — it has
// nothing to consume, so it could not show a counter moving.
func insertSubscriber(t *testing.T, pool *pgxpool.Pool, email string) int64 {
	t.Helper()
	id := insertUser(t, pool, email)
	makePro(t, pool, id, subscribedUntil)
	return id
}

// proCeiling is the daily ceiling enforcing() pins on the pro plan for one feature.
func proCeiling(s *Store, f Feature) int { return s.cfg.Allowance(TierPro, f).Limit }

// countLedger returns how many consumption rows exist for a (user, feature).
func countLedger(t *testing.T, pool *pgxpool.Pool, userID int64, feature Feature) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM usage_ledger WHERE user_id=$1 AND kind='consume' AND feature=$2`,
		userID, string(feature)).Scan(&n); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	return n
}

// countLimitHits returns how many plan_limit_hits rows exist for a (user, feature) —
// the signal recordLimitHit writes on a real plan-ceiling refusal, read by
// internal/engage/limitnudge's candidate query.
func countLimitHits(t *testing.T, pool *pgxpool.Pool, userID int64, feature Feature) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM plan_limit_hits WHERE user_id=$1 AND feature=$2`,
		userID, string(feature)).Scan(&n); err != nil {
		t.Fatalf("count limit hits: %v", err)
	}
	return n
}

func usedOn(t *testing.T, pool *pgxpool.Pool, userID int64, feature Feature, day time.Time) int {
	t.Helper()
	var n int
	err := pool.QueryRow(context.Background(),
		`SELECT used FROM usage_daily WHERE user_id=$1 AND feature=$2 AND day=$3`,
		userID, string(feature), pgtype.Date{Time: day, Valid: true}).Scan(&n)
	if err != nil {
		t.Fatalf("read counter for %v: %v", day, err)
	}
	return n
}

func TestConsumeSpendsTheDailyAllowanceThenRefuses(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "consume-allowance@example.test")

	limit := proCeiling(s, FeatureFit)
	for i := range limit {
		d, err := s.Consume(ctx, user, FeatureFit, jobRef(i))
		if err != nil {
			t.Fatalf("consumption %d of %d was refused: %v", i+1, limit, err)
		}
		if d.Used != i+1 {
			t.Fatalf("after consumption %d, Used = %d", i+1, d.Used)
		}
	}

	d, err := s.Consume(ctx, user, FeatureFit, jobRef(limit))
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("the consumption past the allowance returned %v, want ErrRefused", err)
	}
	if d.Allowed || d.Charge != 0 {
		t.Fatalf("a refusal reported allowed=%v charge=%d", d.Allowed, d.Charge)
	}
	if got := countLedger(t, pool, user, FeatureFit); got != limit {
		t.Fatalf("%d ledger rows after a refusal, want %d — a refusal must write nothing", got, limit)
	}
	if !d.ResetsAt.Equal(time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the refusal reports ResetsAt %v, want the next UTC midnight", d.ResetsAt)
	}
	if got := countLimitHits(t, pool, user, FeatureFit); got != 1 {
		t.Errorf("plan_limit_hits rows after the refusal = %d, want 1 — this is the signal "+
			"cmd/limit-nudge-mail's candidate query reads", got)
	}

	// A second refusal the same day must not grow the row count — the dedup key is
	// (user, feature, day), not one row per refused request.
	if _, err := s.Consume(ctx, user, FeatureFit, jobRef(limit+1)); !errors.Is(err, ErrRefused) {
		t.Fatalf("a second over-the-limit consumption returned %v, want ErrRefused", err)
	}
	if got := countLimitHits(t, pool, user, FeatureFit); got != 1 {
		t.Errorf("plan_limit_hits rows after a second same-day refusal = %d, want still 1", got)
	}
}

func TestConsumeIsIdempotentByRef(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "consume-idempotent@example.test")

	const first = "the-job-under-test"
	if _, err := s.Consume(ctx, user, FeatureFit, first); err != nil {
		t.Fatalf("first consumption: %v", err)
	}
	// Spend the rest of the allowance on other references, then re-submit the first.
	for i := 1; i < proCeiling(s, FeatureFit); i++ {
		if _, err := s.Consume(ctx, user, FeatureFit, jobRef(i)); err != nil {
			t.Fatalf("consumption %d: %v", i, err)
		}
	}

	d, err := s.Consume(ctx, user, FeatureFit, first)
	if err != nil {
		t.Fatalf("re-submitting an already-charged reference with no allowance left was refused: %v", err)
	}
	if d.Charge != 0 {
		t.Errorf("the repeat charged %d, want 0", d.Charge)
	}
	if got, want := countLedger(t, pool, user, FeatureFit), proCeiling(s, FeatureFit); got != want {
		t.Errorf("%d ledger rows, want %d — the repeat wrote a second row", got, want)
	}
}

func TestANewDayNeedsNothingReset(t *testing.T) {
	yesterday := time.Date(2026, 9, 15, 23, 30, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), yesterday)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "consume-rollover@example.test")

	for i := range proCeiling(s, FeatureFit) {
		if _, err := s.Consume(ctx, user, FeatureFit, jobRef(i)); err != nil {
			t.Fatalf("consumption %d: %v", i, err)
		}
	}
	if _, err := s.Consume(ctx, user, FeatureFit, "job-over"); !errors.Is(err, ErrRefused) {
		t.Fatalf("expected the allowance to be spent, got %v", err)
	}

	// Midnight passes. Nothing runs; the store simply asks a different day.
	s.now = func() time.Time { return yesterday.Add(time.Hour) }

	d, err := s.Consume(ctx, user, FeatureFit, "job-next-day")
	if err != nil {
		t.Fatalf("the first consumption of a new day was refused: %v", err)
	}
	if d.Used != 1 {
		t.Errorf("the new day starts at Used = %d, want 1 — yesterday's consumption carried over", d.Used)
	}
	if got := usedOn(t, pool, user, FeatureFit, Day(yesterday)); got != proCeiling(s, FeatureFit) {
		t.Errorf("yesterday's counter now reads %d; a rollover must leave history alone, not rewrite it", got)
	}
}

func TestReleaseGivesBackTheDayItTookFrom(t *testing.T) {
	lateYesterday := time.Date(2026, 9, 15, 23, 59, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), lateYesterday)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "release-boundary@example.test")

	if _, err := s.Consume(ctx, user, FeatureFit, "job-boundary"); err != nil {
		t.Fatalf("consumption: %v", err)
	}

	// The work fails two minutes later, on the other side of midnight.
	s.now = func() time.Time { return lateYesterday.Add(2 * time.Minute) }
	if err := s.Release(ctx, user, FeatureFit, "job-boundary"); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if got := usedOn(t, pool, user, FeatureFit, Day(lateYesterday)); got != 0 {
		t.Errorf("yesterday's counter reads %d after the release, want 0 — the release credited the wrong day", got)
	}
	var todayRows int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM usage_daily WHERE user_id=$1 AND feature=$2 AND day=$3`,
		user, string(FeatureFit), pgtype.Date{Time: Day(lateYesterday.Add(2 * time.Minute)), Valid: true},
	).Scan(&todayRows); err != nil {
		t.Fatalf("count today's counters: %v", err)
	}
	if todayRows != 0 {
		t.Error("the release created a counter for today; it would have handed back an allowance the user never spent today")
	}
}

func TestReleaseIsSafeToCallBlind(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "release-blind@example.test")

	// Nothing was ever charged under this reference.
	if err := s.Release(ctx, user, FeatureFit, "never-charged"); err != nil {
		t.Fatalf("releasing an uncharged reference errored: %v — every failure path must be able to call this blind", err)
	}

	if _, err := s.Consume(ctx, user, FeatureFit, "job-1"); err != nil {
		t.Fatalf("consumption: %v", err)
	}
	for range 2 {
		if err := s.Release(ctx, user, FeatureFit, "job-1"); err != nil {
			t.Fatalf("Release: %v", err)
		}
	}
	if got := usedOn(t, pool, user, FeatureFit, Day(now)); got != 0 {
		t.Errorf("counter reads %d after a double release, want 0 — the second release gave back an allowance nobody took", got)
	}

	// The reference is chargeable again, so the retry is charged exactly once.
	if _, err := s.Consume(ctx, user, FeatureFit, "job-1"); err != nil {
		t.Fatalf("the released reference could not be charged again: %v", err)
	}
	if got := usedOn(t, pool, user, FeatureFit, Day(now)); got != 1 {
		t.Errorf("counter reads %d after the retry, want 1", got)
	}
}

// A release must leave a trace. Deleting the row would free the reference and erase the
// fact that a reservation was ever taken — exactly the hole an append-only ledger exists
// to prevent, and the one thing nobody could reconstruct afterwards.
func TestAReleaseIsRecordedNotErased(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "release-recorded@example.test")

	if _, err := s.Consume(ctx, user, FeatureFit, "job-traced"); err != nil {
		t.Fatalf("consumption: %v", err)
	}
	if err := s.Release(ctx, user, FeatureFit, "job-traced"); err != nil {
		t.Fatalf("Release: %v", err)
	}

	var kind string
	if err := pool.QueryRow(ctx,
		`SELECT kind FROM usage_ledger WHERE user_id=$1 AND feature=$2 AND ref=$3`,
		user, string(FeatureFit), "job-traced").Scan(&kind); err != nil {
		t.Fatalf("the released entry vanished from the ledger: %v", err)
	}
	if kind != "release" {
		t.Errorf("the entry reads %q, want \"release\"", kind)
	}
	// And it no longer counts as a consumption, so the day's counter stays derivable from
	// the ledger by summing only what was actually spent.
	if got := countLedger(t, pool, user, FeatureFit); got != 0 {
		t.Errorf("%d consumptions remain, want 0", got)
	}
}

func TestConcurrentConsumptionsNeverOversell(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "consume-race@example.test")

	limit := proCeiling(s, FeatureFit)
	const attempts = 12

	var wg sync.WaitGroup
	allowed := make([]bool, attempts)
	for i := range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := s.Consume(ctx, user, FeatureFit, jobRef(i))
			allowed[i] = err == nil && d.Allowed
		}()
	}
	wg.Wait()

	granted := 0
	for _, ok := range allowed {
		if ok {
			granted++
		}
	}
	if granted != limit {
		t.Fatalf("%d of %d simultaneous requests were allowed, want exactly %d — the row lock did not serialise them", granted, attempts, limit)
	}
	if got := countLedger(t, pool, user, FeatureFit); got != limit {
		t.Fatalf("%d ledger rows, want %d", got, limit)
	}
	if got := usedOn(t, pool, user, FeatureFit, Day(now)); got != limit {
		t.Fatalf("counter reads %d, want %d — it disagrees with the ledger it is derived from", got, limit)
	}
}

func TestProIsUnlimitedUntilTheFairUseGuard(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, DefaultConfig().Enforcing(), now)
	ctx := context.Background()
	user := insertUser(t, pool, "pro-guard@example.test")
	makePro(t, pool, user, now.Add(30*24*time.Hour))

	guard := s.cfg.Allowance(TierPro, FeatureFit).Limit
	for i := range guard {
		d, err := s.Consume(ctx, user, FeatureFit, jobRef(i))
		if err != nil {
			t.Fatalf("pro consumption %d of %d was refused: %v", i+1, guard, err)
		}
		if !d.Unlimited {
			t.Fatalf("a pro decision reported a countable limit of %d", d.Limit)
		}
	}

	d, err := s.Consume(ctx, user, FeatureFit, jobRef(guard))
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("a pro account past its fair-use guard was allowed (err %v)", err)
	}
	if !d.FairUse {
		t.Error("the refusal is not marked as a fair-use one, so the surface would show it as a plan ceiling")
	}
	if got := countLimitHits(t, pool, user, FeatureFit); got != 0 {
		t.Errorf("plan_limit_hits rows after a fair-use refusal = %d, want 0 — the guard is "+
			"infrastructure defence, not a plan ceiling worth an upgrade nudge", got)
	}
}

func TestALapsedSubscriptionFallsBackToFree(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertUser(t, pool, "pro-lapsed@example.test")
	makePro(t, pool, user, now.Add(-time.Hour))

	tier, err := s.Tier(ctx, user)
	if err != nil {
		t.Fatalf("Tier: %v", err)
	}
	if tier != TierFree {
		t.Fatalf("a lapsed subscription reads as %q; it expires by itself, with nothing to sweep", tier)
	}
}

func TestUsageReportsTheWholePlan(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertSubscriber(t, pool, "usage-report@example.test")

	if _, err := s.Consume(ctx, user, FeatureFit, "job-1"); err != nil {
		t.Fatalf("consumption: %v", err)
	}

	tier, usage, resets, err := s.Usage(ctx, user)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if tier != TierPro {
		t.Errorf("tier = %q, want pro", tier)
	}
	if len(usage) != len(AllFeatures()) {
		t.Fatalf("Usage reported %d features, want %d — an untouched feature must still be listed", len(usage), len(AllFeatures()))
	}
	for _, u := range usage {
		switch u.Feature {
		case FeatureFit:
			if u.Used != 1 || u.Limit != proCeiling(s, FeatureFit) {
				t.Errorf("fit usage = %+v", u)
			}
		case FeatureTailor, FeatureAssistant, FeatureDictation, FeatureCoverLetter, FeatureAutoApply,
			FeatureMailReply, FeatureRecruiterContact, FeatureSupport:
			if u.Used != 0 {
				t.Errorf("%q reports %d used without ever being touched", u.Feature, u.Used)
			}
		default:
			t.Errorf("Usage reported unknown feature %q", u.Feature)
		}
	}
	if !resets.Equal(time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Usage reports ResetsAt %v, want the next UTC midnight", resets)
	}
}

func TestUsageOnProReportsUnlimited(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, DefaultConfig().Enforcing(), now)
	ctx := context.Background()
	user := insertUser(t, pool, "usage-pro@example.test")
	makePro(t, pool, user, now.Add(24*time.Hour))

	_, usage, _, err := s.Usage(ctx, user)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	for _, u := range usage {
		// auto-apply and recruiter contacts are the deliberate exceptions to "pro is the same
		// product without the ceilings": pro carries a real daily count there, and it is what
		// the tier above is sold on. Asserted as a countable limit rather than skipped, so the
		// day somebody makes one unlimited this test says so.
		if u.Feature == FeatureAutoApply || u.Feature == FeatureRecruiterContact {
			if u.Unlimited {
				t.Errorf("%q reports unlimited to a pro caller; its ceiling is what "+
					"the tier above is sold on", u.Feature)
			}
			continue
		}
		if !u.Unlimited {
			t.Errorf("%q reports a countable limit to a pro caller; pro is the same product without the ceilings", u.Feature)
		}
	}
}

func TestShadowModeRecordsWithoutRefusing(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, shadowCeiling(), now) // enforcement off
	ctx := context.Background()
	user := insertSubscriber(t, pool, "shadow-mode@example.test")

	limit := proCeiling(s, FeatureFit)
	over := limit + 3
	shadowed := 0
	for i := range over {
		d, err := s.Consume(ctx, user, FeatureFit, jobRef(i))
		if err != nil {
			t.Fatalf("shadow mode refused consumption %d: %v", i+1, err)
		}
		if d.Shadowed {
			shadowed++
		}
	}
	if shadowed != over-limit {
		t.Errorf("%d consumptions were flagged as would-have-been-refused, want %d — that flag is the measurement the shadow run collects", shadowed, over-limit)
	}
	if got := usedOn(t, pool, user, FeatureFit, Day(now)); got != over {
		t.Errorf("counter reads %d, want %d — shadow mode must still count, or it describes a day that did not happen", got, over)
	}
}

// A free account has no AI at all, whatever the configuration and whatever the ledger
// already holds: Consume refuses it before reading any allowance, and writes nothing.
func TestConsumeRefusesAFreeAccount(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, enforcing(), now)
	ctx := context.Background()
	user := insertUser(t, pool, "consume-free@example.test")

	d, err := s.Consume(ctx, user, FeatureFit, "job-1")
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("a free account's consumption returned %v, want ErrRefused", err)
	}
	if d.Allowed || d.Tier != TierFree {
		t.Errorf("decision = %+v, want a refusal on the free tier", d)
	}
	if got := countLedger(t, pool, user, FeatureFit); got != 0 {
		t.Errorf("%d ledger rows after a free refusal, want 0", got)
	}
}

func TestRequirePaid(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	s, pool := newStore(t, DefaultConfig(), now)
	ctx := context.Background()

	free := insertUser(t, pool, "require-free@example.test")
	if tier, err := s.RequirePaid(ctx, free); !errors.Is(err, ErrPaymentRequired) || tier != TierFree {
		t.Errorf("free: RequirePaid = (%q, %v), want (free, ErrPaymentRequired)", tier, err)
	}

	lapsed := insertUser(t, pool, "require-lapsed@example.test")
	makePro(t, pool, lapsed, now.Add(-time.Second))
	if _, err := s.RequirePaid(ctx, lapsed); !errors.Is(err, ErrPaymentRequired) {
		t.Errorf("lapsed pro: RequirePaid error = %v, want ErrPaymentRequired — an expired entitlement is free", err)
	}

	pro := insertSubscriber(t, pool, "require-pro@example.test")
	if tier, err := s.RequirePaid(ctx, pro); err != nil || tier != TierPro {
		t.Errorf("pro: RequirePaid = (%q, %v), want (pro, nil)", tier, err)
	}

	ultra := insertUser(t, pool, "require-ultra@example.test")
	if _, err := pool.Exec(ctx, `UPDATE users SET ultra_until_granted = $2 WHERE id = $1`, ultra, subscribedUntil); err != nil {
		t.Fatalf("make ultra: %v", err)
	}
	if tier, err := s.RequirePaid(ctx, ultra); err != nil || tier != TierUltra {
		t.Errorf("ultra: RequirePaid = (%q, %v), want (ultra, nil)", tier, err)
	}

	// A read that fails is not an answer. It comes back as the error it is, never as
	// ErrPaymentRequired (which a caller renders as an upgrade prompt) and never as nil.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.RequirePaid(cancelled, pro); err == nil || errors.Is(err, ErrPaymentRequired) {
		t.Errorf("a failed read: RequirePaid error = %v, want the read's own error", err)
	}
}

// jobRef makes a distinct reference per attempt, standing in for a job id.
func jobRef(i int) string { return "job-" + strconv.Itoa(i) }

// A support refusal is the same daily limit for every tier, so it must not feed the
// "Pro removes this limit" mail: Pro removes nothing here.
func TestASupportRefusalIsNotAPlanLimitHit(t *testing.T) {
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	cfg := enforcing()
	cfg.SupportMessagesPerDay = 1
	s, pool := newStore(t, cfg, now)
	ctx := context.Background()
	user := insertUser(t, pool, "support-refusal@example.test")

	if _, err := s.ConsumeSupport(ctx, user, "turn-1"); err != nil {
		t.Fatalf("the first support message was refused: %v", err)
	}
	if _, err := s.ConsumeSupport(ctx, user, "turn-2"); !errors.Is(err, ErrRefused) {
		t.Fatalf("the message past the limit returned %v, want ErrRefused", err)
	}
	if got := countLimitHits(t, pool, user, FeatureSupport); got != 0 {
		t.Fatalf("%d plan_limit_hits rows for a support refusal, want 0", got)
	}
}
