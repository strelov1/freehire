package nudge

import (
	"context"
	"fmt"

	"github.com/strelov1/freehire/internal/application/userjob"

	"github.com/strelov1/freehire/internal/platform/db"
)

// matchApplyPending records a reminder per prepared-but-unsent application. The query
// owns the age window and the per-account cooldown.
func (r *Runner) matchApplyPending(ctx context.Context, stats *Stats) error {
	pending, err := r.store.ListApplyPendingCandidates(ctx, db.ListApplyPendingCandidatesParams{
		MinAgeDays:   r.cfg.ApplyPendingMinAgeDays,
		WindowDays:   r.cfg.ApplyPendingWindowDays,
		CooldownDays: r.cfg.ApplyPendingCooldownDays,
	})
	if err != nil {
		return fmt.Errorf("list apply-pending candidates: %w", err)
	}
	for _, p := range pending {
		if !p.JobID.Valid {
			continue // defensive: the query's JOIN already guarantees it is set
		}
		affected, err := r.store.RecordNudge(ctx, db.RecordNudgeParams{
			UserID: p.UserID, JobID: p.JobID.Int64, Kind: string(KindApplyPending),
			EpisodeKey: p.CreatedAt,
		})
		if err != nil {
			return fmt.Errorf("record apply-pending nudge: %w", err)
		}
		stats.Matched += int(affected)
	}
	return nil
}

// withoutOptIn reports the kinds sent without the nudge opt-in: each answers something the
// candidate started themselves (an auto-apply attempt, an application they prepared).
func withoutOptIn(kind Kind) bool {
	return isAutoApplyOutcome(kind) || kind == KindApplyPending
}

// applyPendingActionable re-derives an apply-pending reminder from the live row: the
// application is still prepared and unsent on an open job, and the account has not turned
// its activity mail off. Sent without the opt-in, so a missing settings row is a yes, but
// an explicit enabled = false (the activity unsubscribe link writes it) is a no.
func applyPendingActionable(info db.GetNudgeForDeliveryRow, stage string) bool {
	if info.HasNotificationSettings && !info.NotificationsEnabled {
		return false
	}
	return info.JobOpen && info.ApplicationExists && userjob.Stage(stage) == userjob.StagePreparing && !info.AppliedAt.Valid
}
