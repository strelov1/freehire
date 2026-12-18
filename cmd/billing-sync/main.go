// Command billing-sync repairs what webhook delivery lost. Schedule it hourly.
//
// The provider retries a delivery for up to three days and then stops, and an endpoint it
// decides is broken can be disabled sooner; after either, this worker is the ONLY path by
// which a paid subscription becomes Pro. Three passes:
//
//  1. apply events the webhook recorded but could not apply (provider unreachable, pool
//     saturated, process died between the two);
//  2. re-read subscriber state for accounts whose plan expiry is near, catching a renewal
//     whose webhook never arrived;
//  3. settle referral rewards: earn the ones whose invitee has an invoice that actually
//     collected, then place the earned ones on their referrers' balances. Stripe only: a
//     store subscription produces no invoice we can read.
//
// A fourth, sponsored housekeeping pass (sponsoredSweeps) ends campaigns of closed jobs and,
// just after UTC midnight, requeues capped campaigns' jobs for the search index.
//
// The second pass reaches its candidates through what each provider can address them by (the
// stored customer binding for Stripe, the store entitlement column for RevenueCat), so it walks
// accounts that have transacted rather than every account.
//
// BOTH PROVIDERS ARE RECONCILED, each against its own events and source column, independently:
// one provider being unreachable must not stop the other.
//
// Needs DATABASE_URL and the credentials of at least one provider. With neither it is a no-op
// that never opens the pool.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/engage/ga4mp"
	"github.com/strelov1/freehire/internal/engage/jobremoval"
	"github.com/strelov1/freehire/internal/engage/sponsored"
	"github.com/strelov1/freehire/internal/identity/billing"
	"github.com/strelov1/freehire/internal/identity/promo"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

const (
	// maxPerRunDefault bounds one run so a backlog cannot outlive its timer: systemd will not
	// start a second instance while the first is active, so an unbounded run skips firings.
	maxPerRunDefault = 500

	// expiryWindow is how far either side of now the second pass looks: anything within a day
	// of lapsing is either about to renew or has just failed to.
	expiryWindow = 24 * time.Hour
)

func main() { worker.Main(run) }

func run() int {
	// Gate before Bootstrap: with no provider credentials the deployment must run without
	// touching the database at all.
	stripeCfg := billing.ConfigFromEnv()
	storeCfg := billing.RevenueCatConfigFromEnv()
	if !stripeCfg.Enabled() && !storeCfg.Enabled() {
		log.Print("billing-sync: no billing provider is configured, nothing to reconcile")
		return worker.Skip("STRIPE_SECRET_KEY+STRIPE_WEBHOOK_SECRET+STRIPE_PRICE_IDS+REVENUECAT_API_KEY+REVENUECAT_WEBHOOK_SECRET")
	}

	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()

	queries := db.New(pool)
	max := worker.EnvInt32OrDefault("BILLING_SYNC_MAX_PER_RUN", maxPerRunDefault)

	stripeSvc := billing.New(stripeCfg, queries)
	// Sponsored top-ups (one-off payments) are credited through this seam, here as in the API:
	// an unprocessed top-up event is replayed by pass one below.
	sponsoredSvc := sponsored.New(pool).WithRefunder(stripeSvc)
	stripeSvc.SetTopupCrediter(sponsoredSvc)
	// So are paid job removals: a removal whose webhook could not be applied is replayed here too.
	stripeSvc.SetJobRemover(jobremoval.New(queries, jobremoval.PurgerFromEnv()))
	// A purchase whose webhook could not be applied inline is reported when it is replayed here.
	if ga := ga4mp.FromEnv(os.Getenv); ga != nil {
		stripeSvc.SetPurchaseReporter(ga)
	}

	// Named so every log line says which provider it is about.
	passes := []struct {
		name string
		svc  reconcilable
	}{
		{"stripe", stripeSvc},
		{"revenuecat", billing.NewRevenueCat(storeCfg, queries)},
	}

	var failures int
	for _, p := range passes {
		if !p.svc.Enabled() {
			continue
		}
		applied, failed := applyPending(ctx, p.name, p.svc, max)
		refreshed, refreshFailed := refreshNearExpiry(ctx, p.name, p.svc, max)
		failures += failed + refreshFailed

		log.Printf("billing-sync: provider=%s applied=%d refreshed=%d failed=%d",
			p.name, applied, refreshed, failed+refreshFailed)
	}

	// The referral pass rides here rather than in a binary of its own: same database, same
	// Stripe credentials, same kind of repair work, and a new binary needs a systemd unit that
	// lives only on the production host. Stripe only, since a store subscription produces no
	// invoice we can read.
	if stripeCfg.Enabled() {
		failures += settleRewardsLocked(ctx, pool, stripeSvc, queries, max)
		// Money that must go back to a sponsor and has not (a refund call that failed at
		// rejection, or a payment for a campaign already dead).
		refunded, err := sponsoredSvc.RefundPending(ctx, max)
		if err != nil {
			log.Printf("billing-sync: sponsored refunds: %v", err)
			failures++
		}
		log.Printf("billing-sync: sponsored refunds=%d", refunded)
	}
	failures += sponsoredSweeps(ctx, sponsoredSvc, time.Now())
	return worker.ExitCode(failures, 0)
}

// sponsoredSweeper is the housekeeping a sponsored campaign needs that no request triggers.
type sponsoredSweeper interface {
	EndClosedJobs(ctx context.Context) (int64, error)
	RequeueDailyCapJobs(ctx context.Context) (int64, error)
}

// capResetWindowHours is how many hours after UTC midnight the daily-cap requeue runs. The
// timer is hourly, so three tries survive a skipped firing, and the rest of the day does no
// needless reindexing.
const capResetWindowHours = 3

// sponsoredSweeps is the sponsored housekeeping pass:
//
//  1. end the campaigns of jobs that have closed (closed_at is set by many statements, so a
//     sweep stands in for a hook);
//  2. in the first hours of a UTC day, requeue the jobs of active campaigns with a daily cap,
//     since a cap resets at midnight and nothing writes those jobs then, so one whose document
//     went sponsored=false when yesterday's cap was hit would stay hidden.
//
// It needs no provider credential, but the binary only runs where a billing provider is
// configured, which is the only place campaigns can be paid for. A failure is counted and
// never stops the other half.
func sponsoredSweeps(ctx context.Context, svc sponsoredSweeper, now time.Time) int {
	var failures int
	ended, err := svc.EndClosedJobs(ctx)
	if err != nil {
		log.Printf("billing-sync: sponsored: end campaigns of closed jobs: %v", err)
		failures++
	}
	var requeued int64
	if now.UTC().Hour() < capResetWindowHours {
		if requeued, err = svc.RequeueDailyCapJobs(ctx); err != nil {
			log.Printf("billing-sync: sponsored: requeue daily-cap jobs: %v", err)
			failures++
		}
	}
	log.Printf("billing-sync: sponsored ended_closed=%d requeued_capped=%d", ended, requeued)
	return failures
}

// settleRewardsLocked runs the referral pass under an advisory lock, or skips it.
//
// The lock is what makes the per-referrer ceiling a BOUND. A count read in one statement and
// acted on in another is not atomic under READ COMMITTED, and neither is a count evaluated
// inside the UPDATE (the subquery sees the statement's snapshot, not another transaction's
// uncommitted work). Two passes over different pending rewards of one referrer would each see
// the count below the ceiling and each grant.
//
// Non-blocking: this pass is hourly and idempotent, so a second run gives up rather than
// queueing, and a queued run holds a Type=oneshot unit open, which systemd shows as a hang.
func settleRewardsLocked(ctx context.Context, pool *pgxpool.Pool, provider rewardProvider, queries *db.Queries, max int32) int {
	release, held, err := worker.TryLock(ctx, pool, worker.RewardLockKey)
	if err != nil {
		log.Printf("billing-sync: referrals: taking the lock: %v", err)
		return 1
	}
	if !held {
		log.Print("billing-sync: referrals: another run holds the lock, skipping")
		return 0
	}
	defer release()

	return settleRewards(ctx, provider, queries, max)
}

// rewardProvider is what the referral pass needs of Stripe. Narrow on purpose: this pass must
// not be able to touch a subscription.
type rewardProvider interface {
	CheckoutPriceCents(ctx context.Context) (int64, error)
	HasCollectedAtLeast(ctx context.Context, customerID string, minCents int64) (bool, error)
	CreditAccount(ctx context.Context, userID, cents int64, idempotencyKey string) error
}

// settleRewards is the third pass: earn the referral rewards whose invitee has paid, then
// place the earned ones on their referrers' balances.
//
// Both halves are guarded on the row's own state, so the pass is idempotent. A failure here is
// counted but never abandons the run: a reward an hour late is a smaller harm than a skipped
// reconciliation.
func settleRewards(ctx context.Context, provider rewardProvider, queries *db.Queries, max int32) int {
	svc := promo.New(promo.NewQueriesRepository(queries), promo.ConfigFromEnv())

	// Read once per run: it cannot change mid-pass, and a failure to read it must stop the pass
	// rather than let it grant at a guessed price.
	priceCents, err := provider.CheckoutPriceCents(ctx)
	if err != nil {
		log.Printf("billing-sync: referrals: reading the sale price: %v", err)
		return 1
	}

	var failures int
	granted, err := svc.GrantEarned(ctx, max, priceCents, provider)
	if err != nil {
		log.Printf("billing-sync: referrals: granting: %v", err)
		failures++
	}

	delivered, err := svc.DeliverEarned(ctx, max, provider)
	if err != nil {
		log.Printf("billing-sync: referrals: delivering: %v", err)
		failures++
	}

	log.Printf("billing-sync: referrals granted=%d delivered=%d failed=%d", granted, delivered, failures)
	return failures
}

// reconcilable is what this worker needs of a billing provider: the shared engine's surface,
// satisfied by both providers.
type reconcilable interface {
	Enabled() bool
	PendingEvents(ctx context.Context, max int32) ([]db.ListUnprocessedBillingEventsRow, error)
	Apply(ctx context.Context, rowID int64, ev billing.Event) error
	MarkProcessed(ctx context.Context, rowID int64) error
	SubscribersNearExpiry(ctx context.Context, window time.Duration, max int32) ([]int64, error)
	SyncUser(ctx context.Context, userID int64) error
}

// applyPending is the first pass: events recorded by the webhook but never applied. One
// account's failure does not abort the run; the failed row stays unprocessed for the next hour.
func applyPending(ctx context.Context, name string, svc reconcilable, max int32) (applied, failed int) {
	pending, err := svc.PendingEvents(ctx, max)
	if err != nil {
		log.Printf("billing-sync: %s: reading pending events: %v", name, err)
		return 0, 1
	}

	for _, ev := range pending {
		// Replay with the stored row's resolved user: rebuilding the event from the customer id
		// alone would make the retry WEAKER than the first attempt, and an account whose binding
		// never got written would resolve to nobody and be stamped unattributable forever (a
		// stamped row is never retried).
		// The payload rides along: a sponsored top-up is identified by it (see Service.Apply).
		replay := billing.Event{ID: ev.EventID, CustomerID: ev.AppUserID, Type: ev.EventType, Payload: ev.Payload}
		if ev.UserID.Valid {
			replay.UserRef = strconv.FormatInt(ev.UserID.Int64, 10)
		}

		err := svc.Apply(ctx, ev.ID, replay)
		switch {
		case err == nil:
			applied++
		case errors.Is(err, billing.ErrUnknownSubscriber), errors.Is(err, billing.ErrNoSubscription):
			// Nobody can ever apply this (an event about something we do not meter, or an
			// object created outside this integration); stamping keeps it out of the queue.
			log.Printf("billing-sync: %s: event %s (%s) names no account we meter — stamping it", name, ev.EventID, ev.EventType)
			if markErr := svc.MarkProcessed(ctx, ev.ID); markErr != nil {
				log.Printf("billing-sync: %s: stamping event %s: %v", name, ev.EventID, markErr)
				failed++
			}
		default:
			log.Printf("billing-sync: %s: applying event %s: %v", name, ev.EventID, err)
			failed++
		}
	}
	return applied, failed
}

// refreshNearExpiry is the second pass: subscriptions about to lapse or just lapsed, whose
// renewal webhook may never have arrived. It re-reads even when nothing seems changed: the
// column is derived WHOLE from provider state, so a sync that finds nothing writes nothing.
func refreshNearExpiry(ctx context.Context, name string, svc reconcilable, max int32) (refreshed, failed int) {
	ids, err := svc.SubscribersNearExpiry(ctx, expiryWindow, max)
	if err != nil {
		log.Printf("billing-sync: %s: reading subscribers near expiry: %v", name, err)
		return 0, 1
	}

	for _, id := range ids {
		if err := svc.SyncUser(ctx, id); err != nil {
			log.Printf("billing-sync: %s: refreshing user %d: %v", name, id, err)
			failed++
			continue
		}
		refreshed++
	}
	return refreshed, failed
}
