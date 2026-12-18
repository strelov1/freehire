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

// A paid removal of one job posting (the /job-removal page): anyone, with or without an
// account, pays a fixed price and the posting is hidden for good once the payment is in. The
// removal itself lands in internal/engage/jobremoval, which this package cannot import; the seam
// is JobRemover, injected by whoever wires the services.

const (
	// removalKind is metadata.kind on a checkout session (and its payment intent) that removes a job.
	removalKind = "job_removal"

	// defaultRemovalCents is the price of a removal when JOB_REMOVAL_PRICE_CENTS is unset.
	defaultRemovalCents = 10000
)

// Removal is one paid removal, already re-read from the provider, ready to be applied.
type Removal struct {
	SessionID, PaymentIntentID string
	JobID                      int64
	AmountCents                int64
	// PayerEmail is the address the payer gave at checkout, kept with the record.
	PayerEmail string
}

// JobRemover hides a job someone paid to remove. It MUST be idempotent by SessionID: the webhook
// and the reconciler both call it, and either may repeat.
type JobRemover interface {
	RemovePaidJob(ctx context.Context, r Removal) error
}

// SetJobRemover wires the removal side. Without it a removal event stays unprocessed (and the
// reconciler retries it) instead of being stamped done with nothing removed.
func (s *Service) SetJobRemover(r JobRemover) { s.remover = r }

// RemovalPriceCents is what one removal costs (JOB_REMOVAL_PRICE_CENTS, default 10000).
func (s *Service) RemovalPriceCents() int64 {
	if s.cfg.JobRemovalCents > 0 {
		return s.cfg.JobRemovalCents
	}
	return defaultRemovalCents
}

func jobRemovalCentsFromEnv() int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("JOB_REMOVAL_PRICE_CENTS")), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// JobRemovalURL is where a payer goes to pay for removing one job. label names the posting on
// the payment page and the receipt, so the payer can see it is the right one.
func (s *Service) JobRemovalURL(ctx context.Context, jobID int64, label string) (string, error) {
	if !s.cfg.Enabled() {
		return "", ErrDisabled
	}
	if !s.cfg.CanCheckout() {
		return "", ErrNoCheckout
	}
	base := s.cfg.SiteURL + "/job-removal?removal="
	return s.client.createPaymentCheckoutSession(ctx, paymentCheckout{
		Name:       "Removal of the job posting " + label + " from freehire",
		Cents:      s.RemovalPriceCents(),
		Metadata:   map[string]string{"kind": removalKind, "job_id": strconv.FormatInt(jobID, 10)},
		SuccessURL: base + "success", CancelURL: base + "cancel",
	}, uuid.NewString())
}

// removeJob applies a paid session applyPayment has already re-read and checked. The amount is
// not compared with the current price: the payer paid what the page asked when they opened it.
func (s *Service) removeJob(ctx context.Context, sess paymentSession) error {
	if s.remover == nil {
		return errors.New("billing: no job remover is wired")
	}
	jobID, err := strconv.ParseInt(sess.Metadata["job_id"], 10, 64)
	if err != nil || jobID <= 0 {
		return fmt.Errorf("%w: session %s names no job", ErrPaymentInvalid, sess.ID)
	}
	return s.remover.RemovePaidJob(ctx, Removal{
		SessionID: sess.ID, PaymentIntentID: sess.PaymentIntent,
		JobID: jobID, AmountCents: sess.AmountTotal, PayerEmail: sess.CustomerDetails.Email,
	})
}
