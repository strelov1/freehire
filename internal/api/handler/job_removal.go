package handler

import (
	"context"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/engage/jobremoval"
	"github.com/strelov1/freehire/internal/identity/billing"
	"github.com/strelov1/freehire/internal/platform/db"
)

type removalBilling interface {
	JobRemovalURL(ctx context.Context, jobID int64, label string) (string, error)
	RemovalPriceCents() int64
}

// jobRemovalHandlers open the checkout of a paid job removal. Public: the payer is usually an
// employer without an account. The removal itself happens in the billing webhook once Stripe
// reports the payment (jobremoval.Service.RemovePaidJob).
type jobRemovalHandlers struct {
	svc     *jobremoval.Service
	billing removalBilling
}

// wireJobRemoval builds the handlers and tells billing who removes a paid job (billing cannot
// import engage).
func wireJobRemoval(queries *db.Queries, b *billing.Service) *jobRemovalHandlers {
	svc := jobremoval.New(queries, jobremoval.PurgerFromEnv())
	b.SetJobRemover(svc)
	return &jobRemovalHandlers{svc: svc, billing: b}
}

func (h *jobRemovalHandlers) register(api fiber.Router, contract fiber.Handler) {
	// Each call opens a Stripe session, so an address gets a few a minute.
	api.Post("/job-removals", limiter.New(limiter.Config{
		Max:        10,
		Expiration: time.Minute,
		LimitReached: func(_ *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "too many removal requests, try again in a minute")
		},
	}), contract)
}

func (h *jobRemovalHandlers) CreateJobRemoval(ctx context.Context, req *apigen.JobRemovalRequest) (*apigen.CreateJobRemovalOKHeaders, error) {
	job, err := h.svc.Resolve(ctx, req.Job)
	if errors.Is(err, jobremoval.ErrNotFound) {
		return nil, fiber.NewError(fiber.StatusNotFound, "no listed job posting at that link")
	}
	if err != nil {
		return nil, err
	}
	url, err := h.billing.JobRemovalURL(ctx, job.ID, "“"+job.Title+"” at "+job.Company)
	switch {
	case errors.Is(err, billing.ErrDisabled), errors.Is(err, billing.ErrNoCheckout):
		return nil, fiber.NewError(fiber.StatusNotFound, "payments are not available")
	case err != nil:
		return nil, err
	}
	return &apigen.CreateJobRemovalOKHeaders{CacheControl: noStore, Response: apigen.CreateJobRemovalOK{Data: apigen.JobRemovalCheckout{
		URL: url, JobSlug: job.Slug, JobTitle: job.Title, JobCompany: job.Company, PriceCents: h.billing.RemovalPriceCents(),
	}}}, nil
}
