package handler

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// autoApplyReviewInfoForJob reads the caller's live auto-apply attempt for job, if any, and
// assembles the candidate-facing view the tracker drawer shows. A missing entry returns
// (nil, nil): most tracked jobs never had an attempt.
func autoApplyReviewInfoForJob(ctx context.Context, queries *db.Queries, userID, jobID int64) (*autoapply.AutoApplyReviewInfo, error) {
	row, err := queries.GetAutoApplyQueueEntryForJob(ctx, db.GetAutoApplyQueueEntryForJobParams{UserID: userID, JobID: jobID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	attempt := autoapply.ResolvedAttempt{
		QueueID:        row.ID,
		HasTailoredCV:  row.TailoredCvID != nil,
		ReviewDecision: pgconv.TextString(row.ReviewDecision),
		Blocked:        row.BlockedAt.Valid,
		// Either budget exhausting counts as failed: a dead-lettered submission (failed_at)
		// or a preview pass that never resolved (preview_failed_at); otherwise the entry
		// would read as "tailoring" forever.
		Failed: row.FailedAt.Valid || row.PreviewFailedAt.Valid,
		// Distinct from Failed: a tailoring run that never produced a CV (tailor_failed_at).
		// Folding it in would wrongly say a submission gave up.
		TailorFailed:    row.TailorFailedAt.Valid,
		SubmitUncertain: row.SubmitUncertainAt.Valid,
	}
	if len(row.Unmapped) > 0 {
		if err := json.Unmarshal(row.Unmapped, &attempt.Unmapped); err != nil {
			return nil, fmt.Errorf("decode unmapped fields for queue entry %d: %w", row.ID, err)
		}
	}
	if len(row.ResolvedPreview) > 0 {
		var preview autoapply.ResolvedPreview
		if err := json.Unmarshal(row.ResolvedPreview, &preview); err != nil {
			return nil, fmt.Errorf("decode resolved preview for queue entry %d: %w", row.ID, err)
		}
		attempt.ResolvedPreview = &preview
	}
	return autoapply.AssembleReviewInfo(true, attempt), nil
}
