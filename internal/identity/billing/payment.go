package billing

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"

	"github.com/strelov1/freehire/internal/platform/json"
)

// One-off payments (mode=payment checkout sessions): a sponsored campaign top-up (sponsored.go)
// and a paid job removal (job_removal.go). Each is told apart by metadata.kind on the session
// and its payment intent. They ride the same webhook and reconciler as the subscription, but
// confer nothing on the account: what was bought is applied by a package above identity (engage),
// which this package cannot import, so each kind has a seam the wiring injects.

// ErrPaymentInvalid is what applying a one-off payment returns when it can never be applied (a
// session that is not a paid USD payment of its kind, or names no campaign of the payer). The
// event is stamped processed rather than retried forever; the money is visible in Stripe for a human.
var ErrPaymentInvalid = errors.New("billing: one-off payment cannot be applied")

// paymentCheckout is one one-off checkout: an inline USD price, and the metadata that names
// what it buys.
type paymentCheckout struct {
	Name     string
	Cents    int64
	Metadata map[string]string
	// ClientReference is the paying account (client_reference_id), empty for a payer with none.
	ClientReference       string
	Customer              string
	SuccessURL, CancelURL string
}

// createPaymentCheckoutSession opens a one-off hosted payment page (mode=payment) with an inline
// price, and returns where to send the browser. The metadata is on the session AND the payment
// intent so a refund or dispute can be traced from either.
func (c *client) createPaymentCheckoutSession(ctx context.Context, p paymentCheckout, idempotencyKey string) (string, error) {
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", "usd")
	form.Set("line_items[0][price_data][unit_amount]", fmt.Sprint(p.Cents))
	form.Set("line_items[0][price_data][product_data][name]", p.Name)
	form.Set("success_url", p.SuccessURL)
	form.Set("cancel_url", p.CancelURL)
	for _, prefix := range []string{"metadata", "payment_intent_data[metadata]"} {
		for k, v := range p.Metadata {
			form.Set(prefix+"["+k+"]", v)
		}
	}
	if p.ClientReference != "" {
		form.Set("client_reference_id", p.ClientReference)
	}
	if p.Customer != "" {
		form.Set("customer", p.Customer)
	}

	var out struct {
		URL string `json:"url"`
	}
	if err := c.do(ctx, http.MethodPost, "/checkout/sessions", form, idempotencyKey, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", fmt.Errorf("billing: provider returned a checkout session with no URL")
	}
	return out.URL, nil
}

// paymentSession is the provider's current record of one checkout session.
type paymentSession struct {
	ID              string            `json:"id"`
	Mode            string            `json:"mode"`
	PaymentStatus   string            `json:"payment_status"`
	Currency        string            `json:"currency"`
	AmountTotal     int64             `json:"amount_total"`
	PaymentIntent   string            `json:"payment_intent"`
	Metadata        map[string]string `json:"metadata"`
	CustomerDetails struct {
		Email string `json:"email"`
	} `json:"customer_details"`
}

func (c *client) checkoutSession(ctx context.Context, id string) (paymentSession, error) {
	var out paymentSession
	err := c.do(ctx, http.MethodGet, "/checkout/sessions/"+url.PathEscape(id), nil, "", &out)
	return out, err
}

// RefundPaymentIntent returns a payment in full. The key makes a retry after a lost answer a no-op.
func (s *Service) RefundPaymentIntent(ctx context.Context, paymentIntentID, idempotencyKey string) error {
	if !s.cfg.Enabled() {
		return ErrDisabled
	}
	return s.client.refundPaymentIntent(ctx, paymentIntentID, idempotencyKey)
}

// refundPaymentIntent refunds a payment in full. A refund the provider reports failed is an error;
// one it reports already done is not.
func (c *client) refundPaymentIntent(ctx context.Context, paymentIntentID, idempotencyKey string) error {
	form := url.Values{}
	form.Set("payment_intent", paymentIntentID)
	var out struct {
		Status string `json:"status"`
	}
	if err := c.do(ctx, http.MethodPost, "/refunds", form, idempotencyKey, &out); err != nil {
		// Already refunded (by hand in the dashboard, or under another key) is the outcome wanted;
		// as an error it would be retried by every reconciler pass forever.
		var pe *providerError
		if errors.As(err, &pe) && pe.Code() == "charge_already_refunded" {
			return nil
		}
		return err
	}
	if out.Status == "failed" || out.Status == "canceled" {
		return fmt.Errorf("billing: refund of %s ended %s", paymentIntentID, out.Status)
	}
	return nil
}

// paymentSignal reads what a delivery says about a one-off payment: ok is false for every event
// that is not about one. sessionID is empty for an event of the payment that applies nothing (a
// payment_intent or charge event). It is only a pointer to the session; the facts are re-read.
func paymentSignal(ev Event) (kind, sessionID string, ok bool) {
	var obj struct {
		ID       string            `json:"id"`
		Object   string            `json:"object"`
		Metadata map[string]string `json:"metadata"`
	}
	if json.Unmarshal(ev.Payload, &obj) != nil {
		return "", "", false
	}
	kind = obj.Metadata["kind"]
	if kind != topupKind && kind != removalKind {
		return "", "", false
	}
	if obj.Object != "checkout.session" || (ev.Type != "checkout.session.completed" && ev.Type != "checkout.session.async_payment_succeeded") {
		// A payment_intent or charge event of the same payment: nothing to apply, and no
		// subscription to sync either.
		return kind, "", true
	}
	return kind, obj.ID, true
}

// Apply is the engine's Apply, followed by the GA4 purchase of a paid checkout (see
// reportPurchase), except for a one-off payment: that is applied from a RE-READ
// session (a webhook is a signal, not a fact) and the event is stamped processed only after it
// was applied, so a failed apply stays for cmd/billing-sync. No subscription sync runs: a
// payment-mode session creates none, and a sync that found no customer would get the event
// stamped as unattributable.
func (s *Service) Apply(ctx context.Context, rowID int64, ev Event) error {
	kind, session, ok := paymentSignal(ev)
	if !ok {
		if err := s.engine.Apply(ctx, rowID, ev); err != nil {
			return err
		}
		s.reportPurchase(ctx, ev)
		return nil
	}
	if session != "" {
		if err := s.applyPayment(ctx, kind, session); err != nil {
			if !errors.Is(err, ErrPaymentInvalid) {
				return err
			}
			log.Printf("billing: one-off payment %s (%s) cannot be applied, stamping it: %v", session, kind, err)
		}
	}
	return s.MarkProcessed(ctx, rowID)
}

// applyPayment re-reads the session and applies it only if it is a paid USD payment-mode
// session of the kind the delivery named.
func (s *Service) applyPayment(ctx context.Context, kind, sessionID string) error {
	// An unwired seam fails before the re-read, so the event stays for the reconciler even when
	// the session turns out unpaid.
	if err := s.paymentSeamWired(kind); err != nil {
		return err
	}
	sess, err := s.client.checkoutSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess.Metadata["kind"] != kind || sess.Mode != "payment" || sess.Currency != "usd" {
		return fmt.Errorf("%w: session %s is not a USD %s payment", ErrPaymentInvalid, sessionID, kind)
	}
	if sess.PaymentStatus != "paid" {
		// Async methods complete unpaid first; async_payment_succeeded comes later and applies.
		return nil
	}
	if sess.AmountTotal <= 0 || sess.PaymentIntent == "" {
		return fmt.Errorf("%w: session %s has no amount or payment", ErrPaymentInvalid, sessionID)
	}
	if kind == removalKind {
		return s.removeJob(ctx, sess)
	}
	return s.creditTopup(ctx, sess)
}

// paymentSeamWired reports a kind whose apply side was never wired (see SetTopupCrediter and
// SetJobRemover).
func (s *Service) paymentSeamWired(kind string) error {
	if kind == removalKind && s.remover == nil {
		return errors.New("billing: no job remover is wired")
	}
	if kind == topupKind && s.crediter == nil {
		return errors.New("billing: no sponsored top-up crediter is wired")
	}
	return nil
}
