package nudge

import (
	"context"
	"fmt"
)

// matchAutoApply records the KindAutoApply* nudges: the three terminal outcomes of an
// unattended attempt, and the reminder that a tailored entry waits for review.
func (r *Runner) matchAutoApply(ctx context.Context, stats *Stats) error {
	submitted, err := r.store.ListAutoApplySubmittedCandidates(ctx, r.cfg.AutoApplyOutcomeWindowDays)
	if err != nil {
		return fmt.Errorf("list auto-apply-submitted candidates: %w", err)
	}
	for _, s := range submitted {
		if !s.JobID.Valid || !s.OccurredAt.Valid {
			continue // defensive: the query's WHERE clause already guarantees both are set
		}
		if err := r.record(ctx, stats, KindAutoApplySubmitted, s.UserID, s.JobID.Int64, s.OccurredAt); err != nil {
			return err
		}
	}

	blocked, err := r.store.ListAutoApplyBlockedCandidates(ctx, r.cfg.AutoApplyOutcomeWindowDays)
	if err != nil {
		return fmt.Errorf("list auto-apply-blocked candidates: %w", err)
	}
	for _, b := range blocked {
		if err := r.record(ctx, stats, KindAutoApplyBlocked, b.UserID, b.JobID, b.BlockedAt); err != nil {
			return err
		}
	}

	failed, err := r.store.ListAutoApplyFailedCandidates(ctx, r.cfg.AutoApplyOutcomeWindowDays)
	if err != nil {
		return fmt.Errorf("list auto-apply-failed candidates: %w", err)
	}
	for _, f := range failed {
		if err := r.record(ctx, stats, KindAutoApplyFailed, f.UserID, f.JobID, f.FailedAt); err != nil {
			return err
		}
	}

	ready, err := r.store.ListAutoApplyReviewReadyCandidates(ctx, r.cfg.AutoApplyReviewWindowDays)
	if err != nil {
		return fmt.Errorf("list auto-apply-review-ready candidates: %w", err)
	}
	for _, q := range ready {
		if err := r.record(ctx, stats, KindAutoApplyReviewReady, q.UserID, q.JobID, q.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}
