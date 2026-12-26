// Package jobremoval is the paid removal of one job posting (the /job-removal page). Anyone,
// with or without an account, names a posting, pays through billing (internal/identity/billing,
// job_removal.go), and once the payment is in the posting is hidden for good: its page,
// shortcode links and search entry are gone, a re-listing at the source does not bring it back,
// and the edge cache is purged so the 404 shows at once. A scam a moderator confirmed goes the
// same way, free of charge (Remove).
//
// billing cannot import this package (engage is above identity), so it calls back through
// billing.JobRemover, which the wiring (handler.go, cmd/billing-sync) sets to a *Service.
package jobremoval

import (
	"context"
	"errors"
	"log"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/identity/billing"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// ErrNotFound is Resolve's answer for a reference that names no public, listed posting.
var ErrNotFound = errors.New("jobremoval: no such job posting")

// Purger drops a removed posting's pages from the edge cache. Best effort: a failure is logged,
// and the cached page expires on its own.
type Purger interface {
	PurgeJob(ctx context.Context, slug string) error
}

// Service resolves postings for the checkout and removes them once paid.
type Service struct {
	q      *db.Queries
	purger Purger
}

var _ billing.JobRemover = (*Service)(nil)

// New builds a Service. A nil purger leaves cached pages to expire.
func New(q *db.Queries, purger Purger) *Service {
	return &Service{q: q, purger: purger}
}

// Job is the posting a reference resolved to.
type Job struct {
	ID                   int64
	Slug, Title, Company string
}

// slugPattern is what a public_slug looks like; anything else is not looked up.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{7,299}$`)

// ParseJobRef reads the posting slug out of what a payer pasted: a freehire job URL (any host,
// any subpage, query or fragment), a /jobs/... path, or the bare slug.
func ParseJobRef(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	path := ref
	if u, err := url.Parse(ref); err == nil && (u.Scheme != "" || strings.HasPrefix(ref, "/")) {
		path = u.Path
	} else if i := strings.Index(ref, "/jobs/"); i >= 0 {
		// A URL pasted without its scheme: freehire.me/jobs/<slug>, maybe with a query or fragment.
		path, _, _ = strings.Cut(ref[i:], "?")
		path, _, _ = strings.Cut(path, "#")
	}
	if rest, ok := strings.CutPrefix(path, "/jobs/"); ok {
		path, _, _ = strings.Cut(rest, "/")
	} else if strings.Contains(path, "/") {
		return "", false
	}
	slug := strings.ToLower(path)
	return slug, slugPattern.MatchString(slug)
}

// Resolve finds the public, listed posting a reference names. A slug that no longer exists is
// resolved by its shortcode (its last eight characters) when that names exactly one posting.
func (s *Service) Resolve(ctx context.Context, ref string) (Job, error) {
	slug, ok := ParseJobRef(ref)
	if !ok {
		return Job{}, ErrNotFound
	}
	j, err := s.q.GetJobBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		rows, lerr := s.q.ListJobsBySlugCode(ctx, slug[len(slug)-8:])
		if lerr != nil {
			return Job{}, lerr
		}
		if len(rows) != 1 {
			return Job{}, ErrNotFound
		}
		j, err = rows[0], nil
	}
	if err != nil {
		return Job{}, err
	}
	if j.IsPrivate {
		return Job{}, ErrNotFound
	}
	return Job{ID: j.ID, Slug: j.PublicSlug, Title: j.Title, Company: j.Company}, nil
}

// RemovePaidJob hides the posting and records the payment, once per checkout session; billing
// calls it after re-reading a paid session. A replay changes nothing and purges nothing.
func (s *Service) RemovePaidJob(ctx context.Context, r billing.Removal) error {
	slugs, err := s.q.RemoveJobPaid(ctx, db.RemoveJobPaidParams{
		JobID: r.JobID, StripeSessionID: r.SessionID, PaymentIntentID: r.PaymentIntentID,
		AmountCents: r.AmountCents, PayerEmail: r.PayerEmail,
	})
	if err != nil {
		return err
	}
	for _, slug := range slugs {
		log.Printf("jobremoval: removed job %d (%s), paid by session %s", r.JobID, slug, r.SessionID)
		if err := s.purge(ctx, slug); err != nil {
			log.Printf("jobremoval: edge purge of %s failed, the cached page expires on its own: %v", slug, err)
		}
	}
	return nil
}

// Remove hides the posting for good without a payment. A failed edge purge is an error, since a
// cached scam page would stay up for a day; repeating the call only purges again.
func (s *Service) Remove(ctx context.Context, jobID int64) error {
	slug, err := s.q.RemoveJob(ctx, jobID)
	if err != nil {
		return err
	}
	return s.purge(ctx, slug)
}

// purge drops a hidden posting's pages from the edge cache.
func (s *Service) purge(ctx context.Context, slug string) error {
	if s.purger == nil {
		return nil
	}
	return s.purger.PurgeJob(ctx, slug)
}
