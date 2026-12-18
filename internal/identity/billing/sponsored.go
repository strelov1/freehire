package billing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// One-off payments that fund a sponsored job campaign (openspec add-sponsored-jobs-cpc); the
// shared one-off machinery is in payment.go. The credit lands in internal/engage/sponsored, which
// this package cannot import (engage is above identity). The seam is TopupCrediter, injected by
// whoever wires the services.

const (
	// topupKind is metadata.kind on a checkout session (and its payment intent) that funds a campaign.
	topupKind = "sponsored_topup"

	// defaultMinTopupCents is the smallest top-up sold when SPONSORED_MIN_TOPUP_CENTS is unset.
	defaultMinTopupCents = 2900
)

// BelowMinimumError is returned by SponsoredTopupURL for an amount under the configured minimum.
type BelowMinimumError struct{ MinCents, GotCents int64 }

func (e *BelowMinimumError) Error() string {
	return fmt.Sprintf("billing: a sponsored top-up is at least %d cents, got %d", e.MinCents, e.GotCents)
}

// Topup is one paid checkout, already re-read from the provider, ready to be credited.
type Topup struct {
	SessionID, PaymentIntentID string
	CampaignID, UserID         int64
	AmountCents                int64
}

// TopupCrediter credits a verified payment to its campaign; ErrPaymentInvalid for a payment that
// can never be credited (no such campaign, or it belongs to someone else). It MUST be idempotent by
// SessionID: the webhook and the reconciler both call it, and either may repeat.
type TopupCrediter interface {
	CreditTopup(ctx context.Context, t Topup) error
}

// SetTopupCrediter wires the sponsored side. Without it a top-up event stays unprocessed (and
// the reconciler retries it) instead of being stamped done with nothing credited.
func (s *Service) SetTopupCrediter(c TopupCrediter) { s.crediter = c }

// minTopupCents reads SPONSORED_MIN_TOPUP_CENTS (default 2900).
func (c Config) minTopupCents() int64 {
	if c.SponsoredMinTopupCents > 0 {
		return c.SponsoredMinTopupCents
	}
	return defaultMinTopupCents
}

func sponsoredMinTopupFromEnv() int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("SPONSORED_MIN_TOPUP_CENTS")), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// SponsoredTopupURL is where this account pays cents into one campaign. The caller has already
// checked the campaign is the user's; the webhook checks it again before crediting.
func (s *Service) SponsoredTopupURL(ctx context.Context, userID, campaignID, cents int64) (string, error) {
	if !s.cfg.Enabled() {
		return "", ErrDisabled
	}
	if !s.cfg.CanCheckout() {
		return "", ErrNoCheckout
	}
	if minCents := s.cfg.minTopupCents(); cents < minCents {
		return "", &BelowMinimumError{MinCents: minCents, GotCents: cents}
	}

	// Reuse a known customer, but never require one: a read failure only costs the linkage.
	var customer string
	if c, err := s.q.GetStripeCustomerID(ctx, userID); err == nil && c.Valid {
		customer = c.String
	}

	user := strconv.FormatInt(userID, 10)
	base := s.cfg.SiteURL + "/my/sponsored?topup="
	return s.client.createPaymentCheckoutSession(ctx, paymentCheckout{
		Name: "Sponsored job budget", Cents: cents,
		Metadata:        map[string]string{"kind": topupKind, "campaign_id": strconv.FormatInt(campaignID, 10), "user_id": user},
		ClientReference: user, Customer: customer,
		SuccessURL: base + "success", CancelURL: base + "cancel",
	}, uuid.NewString())
}

// creditTopup credits a paid session applyPayment has already re-read and checked.
func (s *Service) creditTopup(ctx context.Context, sess paymentSession) error {
	if s.crediter == nil {
		return errors.New("billing: no sponsored top-up crediter is wired")
	}
	campaignID, cErr := strconv.ParseInt(sess.Metadata["campaign_id"], 10, 64)
	userID, uErr := strconv.ParseInt(sess.Metadata["user_id"], 10, 64)
	if cErr != nil || uErr != nil || campaignID <= 0 || userID <= 0 {
		return fmt.Errorf("%w: session %s metadata is incomplete", ErrPaymentInvalid, sess.ID)
	}
	return s.crediter.CreditTopup(ctx, Topup{
		SessionID: sess.ID, PaymentIntentID: sess.PaymentIntent,
		CampaignID: campaignID, UserID: userID, AmountCents: sess.AmountTotal,
	})
}
