//go:build integration

// Integration test for the referral status round trip: a decision or a mark is written as
// its status and read back as the same typed value, and the status guard refuses a second one.
// Run with: go test -tags=integration ./internal/engage/referral/
package referral_test

import (
	"context"
	"errors"
	"testing"

	"github.com/strelov1/freehire/internal/engage/referral"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestReferralStatuses_RoundTripAndGuard(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	repo := referral.NewQueriesRepository(db.New(pool))

	var referrer, seeker, moderator int64
	for email, id := range map[string]*int64{"r@example.test": &referrer, "s@example.test": &seeker, "m@example.test": &moderator} {
		if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(id); err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO companies (slug, name) VALUES ('acme', 'Acme')`); err != nil {
		t.Fatalf("seed company: %v", err)
	}

	offer, err := repo.CreateOffer(ctx, referral.OfferInput{
		UserID: referrer, CompanySlug: "acme", LinkedInURL: "https://www.linkedin.com/in/referrer", ProofKey: "proof/key",
	})
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	if offer.Status != referral.OfferPending {
		t.Errorf("new offer status = %q, want %q", offer.Status, referral.OfferPending)
	}
	decided, err := repo.DecideOffer(ctx, offer.ID, moderator, referral.OfferApproved)
	if err != nil {
		t.Fatalf("DecideOffer: %v", err)
	}
	if decided.Status != referral.OfferApproved {
		t.Errorf("decided offer status = %q, want %q", decided.Status, referral.OfferApproved)
	}
	if _, err := repo.DecideOffer(ctx, offer.ID, moderator, referral.OfferRejected); !errors.Is(err, referral.ErrOfferNotPending) {
		t.Errorf("second decision: error = %v, want ErrOfferNotPending", err)
	}

	req, err := repo.CreateRequest(ctx, referral.RequestInput{
		SeekerUserID: seeker, CompanySlug: "acme", CVKind: referral.CVOriginal,
		LinkedInURL: "https://www.linkedin.com/in/seeker", ContactEmail: "s@example.test",
	})
	if err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
	if req.Status != referral.RequestSent {
		t.Errorf("new request status = %q, want %q", req.Status, referral.RequestSent)
	}
	resolved, err := repo.ResolveRequest(ctx, req.ID, referrer, referral.RequestDeclined)
	if err != nil {
		t.Fatalf("ResolveRequest: %v", err)
	}
	if resolved.Status != referral.RequestDeclined {
		t.Errorf("resolved request status = %q, want %q", resolved.Status, referral.RequestDeclined)
	}
	if _, err := repo.ResolveRequest(ctx, req.ID, referrer, referral.RequestContacted); !errors.Is(err, referral.ErrRequestNotOpen) {
		t.Errorf("second mark: error = %v, want ErrRequestNotOpen", err)
	}
}
