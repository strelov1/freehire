package billing

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
)

// renewalInvoice is the billing_reason of an invoice for the next period of a subscription.
const renewalInvoice = "subscription_cycle"

// cancelledUnpaid reports a live subscription whose customer has cancelled it while its renewal
// is still not paid for. The provider cancels at the period's end and goes on retrying the card
// until then, so the money can be taken days after the customer cancelled.
//
// Only a renewal counts: when it is a plan change that was declined, the customer has already
// paid for the time the subscription still has.
//
// An open invoice counts only once an attempt has failed (past_due). On an active subscription
// the payment is on its way and cannot be stopped (26 hours for an Indian card), and ending the
// subscription would take the money and the access both.
func (s subscription) cancelledUnpaid() bool {
	if s.CancelAt.IsZero() || !entitlingStatuses[s.Status] || s.InvoiceReason != renewalInvoice {
		return false
	}
	switch s.InvoiceStatus {
	case "open":
		return s.Status == "past_due"
	case "draft", "uncollectible", "void":
		// A draft is not charged yet. A void one was voided here by a pass that then failed to
		// end the subscription.
		return true
	}
	return false
}

// endCancelledUnpaid ends every subscription in sub that is cancelledUnpaid, and marks it
// canceled there, so the entitlement derived from sub no longer counts it.
//
// The invoice is voided FIRST: the provider refuses to void one that is being paid, and such a
// subscription is left alone until the event of that payment's outcome. Voiding also closes the
// payment page that the provider's failed-payment email links to, which would otherwise still
// take money for a subscription that has ended.
func (p *stripeProvider) endCancelledUnpaid(ctx context.Context, sub subscriber) error {
	for i, s := range sub.Subscriptions {
		if !s.cancelledUnpaid() {
			continue
		}
		if s.InvoiceStatus == "open" {
			err := p.client.voidInvoice(ctx, s.InvoiceID)
			if refusedByProvider(err) {
				log.Printf("billing: subscription %s was cancelled unpaid, but its invoice %s cannot be voided now: %v", s.ID, s.InvoiceID, err)
				continue
			}
			if err != nil {
				return err
			}
		}
		if err := p.client.cancelSubscription(ctx, s.ID); err != nil {
			return err
		}
		log.Printf("billing: subscription %s was cancelled with invoice %s unpaid: ended it now", s.ID, s.InvoiceID)
		sub.Subscriptions[i].Status = "canceled"
	}
	return nil
}

// EndSubscriptions ends, at once, every subscription this account holds at Stripe, and closes the
// payment pages that could still start one. It is for an account being deleted: nobody would be
// left to cancel them. Nothing is refunded. An account that never bought anything and a customer
// Stripe does not know have nothing to end.
func (s *Service) EndSubscriptions(ctx context.Context, userID int64) error {
	customer, err := s.stripe().customerOf(ctx, userID)
	if errors.Is(err, ErrNoSubscription) {
		return nil
	}
	if err != nil {
		return err
	}
	// After the customer is found: one that a deployment can no longer ask about may still be
	// charged, which is not the same as having nothing to end.
	if !s.cfg.Enabled() {
		return ErrDisabled
	}
	// The pages first: one that was paid a moment ago has its subscription in the read below.
	if err := s.client.expireCheckouts(ctx, customer); err != nil && !unknownToProvider(err) {
		return err
	}
	sub, err := s.client.subscriberState(ctx, customer)
	if unknownToProvider(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, held := range sub.Subscriptions {
		if held.Status == "canceled" || held.Status == "incomplete_expired" {
			continue
		}
		// First, because a retry after a failure passes over a subscription that has ended.
		if held.InvoiceStatus == "open" {
			err := s.client.voidInvoice(ctx, held.InvoiceID)
			if refusedByProvider(err) {
				log.Printf("billing: user %d is leaving, but invoice %s cannot be voided now: %v", userID, held.InvoiceID, err)
			} else if err != nil {
				return err
			}
		}
		if err := s.client.cancelSubscription(ctx, held.ID); err != nil {
			return err
		}
	}
	return nil
}

// expireCheckouts closes every payment page this customer has open. One that has just been paid
// or has run out cannot be closed, and need not be.
func (c *client) expireCheckouts(ctx context.Context, customerID string) error {
	query := url.Values{"customer": {customerID}, "status": {"open"}, "limit": {"100"}}
	var open struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/checkout/sessions?"+query.Encode(), nil, "", &open); err != nil {
		return err
	}
	for _, session := range open.Data {
		err := c.do(ctx, http.MethodPost, "/checkout/sessions/"+url.PathEscape(session.ID)+"/expire", nil, "", nil)
		if err != nil && !refusedByProvider(err) && !unknownToProvider(err) {
			return fmt.Errorf("billing: expiring checkout %s: %w", session.ID, err)
		}
	}
	return nil
}

// cancelSubscription ends a subscription now. The provider's defaults neither credit the unused
// time nor issue a final invoice, and stop collecting the invoices the subscription already has.
// One that has already ended is the outcome wanted.
func (c *client) cancelSubscription(ctx context.Context, id string) error {
	err := c.do(ctx, http.MethodDelete, "/subscriptions/"+url.PathEscape(id), nil, "", nil)
	if unknownToProvider(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("billing: ending subscription %s: %w", id, err)
	}
	return nil
}

// voidInvoice makes an open invoice unpayable. No idempotency key: the provider would replay a
// refusal for a day, long after the payment that caused it is over.
func (c *client) voidInvoice(ctx context.Context, id string) error {
	if err := c.do(ctx, http.MethodPost, "/invoices/"+url.PathEscape(id)+"/void", nil, "", nil); err != nil {
		return fmt.Errorf("billing: voiding invoice %s: %w", id, err)
	}
	return nil
}

// refusedByProvider reports a request the provider understood and declined, as opposed to one
// that may succeed when repeated.
func refusedByProvider(err error) bool {
	var pe *providerError
	return errors.As(err, &pe) && pe.Status == http.StatusBadRequest
}

// unknownToProvider reports an object the provider does not have (any more).
func unknownToProvider(err error) bool {
	var pe *providerError
	return errors.As(err, &pe) && pe.Code() == "resource_missing"
}
