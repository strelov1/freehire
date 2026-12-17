package billing

import (
	"context"
	"log"
	"maps"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// A paid subscription checkout is reported to Google Analytics from here, not from the
// browser: the buyer who closes the tab on the provider's page, or never returns to
// /my/plan, would otherwise never be counted. The analytics client lives in engage, which
// this package cannot import, so the wiring injects it behind PurchaseReporter.

const (
	// MetaGAClientID and MetaGASessionID are the checkout session metadata keys holding the
	// buyer's Google Analytics ids, read from their own `_ga` cookies when checkout started.
	// They exist only for a buyer who accepted analytics, and nothing is reported without one.
	MetaGAClientID  = "ga_client_id"
	MetaGASessionID = "ga_session_id"

	// metaPlan is which price list the checkout's price is in, so the purchase names the plan
	// sold without a second provider read.
	metaPlan = "checkout_plan"
)

// purchaseReportTimeout bounds the session re-read and the analytics call together, within
// whatever is left of the caller's own deadline.
const purchaseReportTimeout = 8 * time.Second

// PurchaseReporter sends one paid purchase to analytics. value is in major units of currency
// and transactionID is stable for the purchase, so a repeat is deduplicated by the receiver.
type PurchaseReporter interface {
	Purchase(ctx context.Context, clientID, sessionID, transactionID, currency, item string, value float64) error
}

// SetPurchaseReporter wires analytics. Without it no purchase is reported and no extra
// provider read is made.
func (s *Service) SetPurchaseReporter(r PurchaseReporter) { s.purchases = r }

// withPlan returns meta plus the plan the price belongs to, leaving the caller's map alone.
func (s *Service) withPlan(meta map[string]string, priceID string) map[string]string {
	out := maps.Clone(meta)
	if out == nil {
		out = make(map[string]string, 1)
	}
	out[metaPlan] = s.cfg.listOf(priceID).tier
	return out
}

// reportPurchase reports a completed subscription checkout, and only after the plan was
// applied, so analytics never decides a payment. Like every webhook it takes just the session
// id from the delivery and re-reads the session: the amount reported is what was paid, not
// what an event says. Every failure is logged and dropped.
//
// A session the buyer left unpaid (an async method) reports when async_payment_succeeded
// arrives; a free one (a full discount) is not a purchase.
func (s *Service) reportPurchase(ctx context.Context, ev Event) {
	if s.purchases == nil || (ev.Type != "checkout.session.completed" && ev.Type != "checkout.session.async_payment_succeeded") {
		return
	}
	var obj struct {
		ID     string `json:"id"`
		Object string `json:"object"`
	}
	if json.Unmarshal(ev.Payload, &obj) != nil || obj.Object != "checkout.session" || obj.ID == "" {
		return
	}
	// Inside the caller's budget, never past it: the webhook answers after Apply, and analytics
	// must not hold that answer up. A purchase that did not fit is logged, not retried.
	ctx, cancel := context.WithTimeout(ctx, purchaseReportTimeout)
	defer cancel()
	sess, err := s.client.checkoutSession(ctx, obj.ID)
	if err != nil {
		log.Printf("billing: GA4 purchase of session %s not reported, session unreadable: %v", obj.ID, err)
		return
	}
	clientID := sess.Metadata[MetaGAClientID]
	if clientID == "" || sess.Mode != "subscription" || sess.PaymentStatus != "paid" || sess.AmountTotal <= 0 || sess.Currency == "" {
		return
	}
	// shortcut: minor units are taken as hundredths, true for the currencies we sell in
	// (USD, EUR). A zero-decimal currency would report a hundredfold value to Google Ads.
	value := float64(sess.AmountTotal) / 100
	if err := s.purchases.Purchase(ctx, clientID, sess.Metadata[MetaGASessionID], sess.ID,
		sess.Currency, sess.Metadata[metaPlan], value); err != nil {
		log.Printf("billing: GA4 purchase of session %s not reported: %v", sess.ID, err)
	}
}
