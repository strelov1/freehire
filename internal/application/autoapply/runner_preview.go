package autoapply

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"

	"github.com/strelov1/freehire/internal/platform/outbox"
)

// PreviewStore is the persistence RunPreviews needs: a second claim predicate over the
// queue table Store covers, plus the write paths a preview can end in. Kept apart from Store
// so Run's callers and fakes do not grow methods they never call; cmd/auto-apply's dbStore
// satisfies both.
type PreviewStore interface {
	// ClaimForPreview leases up to batch entries that have a tailored CV and no resolved
	// preview yet.
	ClaimForPreview(ctx context.Context, batch, leaseSeconds int) ([]Claimed, error)
	// SetPreview persists the resolved answer preview for one entry, fenced on c.ClaimedAt: a
	// claim that has since been taken over writes nothing.
	SetPreview(ctx context.Context, c Claimed, preview ResolvedPreview) error
	// ParkPreview records an attempt whose form could not be previewed at all (a captcha-gated
	// provider, an unscannable page): Store.Park's write, since the real submission would hit
	// the identical outcome, so sharing blocked_at is correct. Fenced on c.ClaimedAt.
	ParkPreview(ctx context.Context, c Claimed, reason string) error
	// FailPreview records a transient failure for one entry's preview resolution on its own
	// attempts/failed_at budget. Deliberately not Store.Fail: sharing that budget let a flaky
	// schema fetch dead-letter a row before a submission was ever attempted. See
	// RecordAutoApplyPreviewFailure. Fenced on c.ClaimedAt: a reclaimed entry records nothing.
	FailPreview(ctx context.Context, c Claimed, errMsg string, maxAttempts int) (deadLettered bool, err error)
	// Withdraw retires an entry whose posting the board reported closed: Store.Withdraw's
	// own contract, reached when PreviewResult.Reason is ReasonJobClosed.
	Withdraw(ctx context.Context, c Claimed, reason string) error
}

// PreviewStats is what a preview run did.
type PreviewStats struct {
	Resolved int
	// Parked counts attempts whose form could not be previewed at all — not a fault, the
	// same reasoning RunStats.Blocked already documents for the submit pass.
	Parked int
	// Withdrawn counts entries retired because the board reported the posting closed.
	Withdrawn    int
	Failed       int
	DeadLettered int
}

// Degraded reports whether a preview run deserves an alert, mirroring RunStats.Degraded's
// own reasoning: a parked attempt is the system correctly declining to guess, never a fault.
func (s PreviewStats) Degraded() bool {
	// Withdrawn counts as a healthy outcome in the total-failure test; see RunStats.Degraded.
	return s.DeadLettered > 0 || (s.Resolved == 0 && s.Parked == 0 && s.Withdrawn == 0 && s.Failed > 0)
}

// RunPreviews claims entries that have a tailored CV and no resolved preview yet, resolves
// each one's answer preview through sidecar, and persists it: the second, independent pass
// cmd/auto-apply makes alongside Run, in the same process, reusing the browser dependency
// only that worker has.
func RunPreviews(ctx context.Context, s PreviewStore, answers AnswerSource, sidecar PreviewSidecar, opts RunOptions) (PreviewStats, error) {
	rn := &previewRun{store: s, answers: answers, sidecar: sidecar, opts: opts}
	result, err := outbox.RunPool(ctx, &outbox.StopOnCancel[Claimed]{Inner: outbox.ClaimFunc[Claimed](s.ClaimForPreview)}, outbox.RunOptions{
		BatchSize:    opts.BatchSize,
		LeaseSeconds: opts.LeaseSeconds,
		Concurrency:  opts.Concurrency,
		MaxPerRun:    opts.MaxPerRun,
	}, rn.process)
	withdrawn := int(rn.withdrawn.Load())
	stats := PreviewStats{
		Resolved:     result.Succeeded,
		Parked:       result.Discarded - withdrawn,
		Withdrawn:    withdrawn,
		Failed:       result.Failed,
		DeadLettered: result.DeadLettered,
	}
	if err != nil {
		return stats, fmt.Errorf("claim auto-apply preview attempts: %w", err)
	}
	return stats, nil
}

type previewRun struct {
	store   PreviewStore
	answers AnswerSource
	sidecar PreviewSidecar
	opts    RunOptions
	// withdrawn counts the entries retired as closed postings, which outbox tallies as
	// Discarded along with parks; PreviewStats keeps the two apart.
	withdrawn atomic.Int64
}

func (rn *previewRun) process(ctx context.Context, c Claimed) outbox.Outcome {
	answers, err := rn.answers.Answers(ctx, c.UserID)
	if err != nil {
		return rn.fail(ctx, c, fmt.Errorf("assemble answers for user %d: %w", c.UserID, err))
	}

	callCtx := ctx
	if rn.opts.CallTimeout > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, rn.opts.CallTimeout)
		defer cancel()
	}

	result, err := rn.sidecar.Preview(callCtx, c, answers)
	if err != nil {
		return rn.fail(ctx, c, err)
	}
	if result.Parked && result.Reason == ReasonJobClosed {
		// The posting is gone: asking the candidate to review a CV for it would be a request
		// nobody can act on.
		if err := rn.store.Withdraw(ctx, c, result.Reason); err != nil {
			log.Printf("auto-apply: withdraw closed-posting preview attempt %d (job %d): %v", c.QueueID, c.JobID, err)
			return outbox.Failed
		}
		rn.withdrawn.Add(1)
		return outbox.Discarded
	}
	if result.Parked {
		// A form-level park (no specific field named) — the same "reason only, no
		// unmapped list" shape Client.Submit's own captcha/unscannable outcomes use.
		if err := rn.store.ParkPreview(ctx, c, result.Reason); err != nil {
			log.Printf("auto-apply: record parked preview attempt %d (job %d): %v", c.QueueID, c.JobID, err)
		}
		return outbox.Discarded
	}
	if err := rn.store.SetPreview(ctx, c, result.Preview); err != nil {
		return rn.fail(ctx, c, fmt.Errorf("persist resolved preview: %w", err))
	}
	return outbox.Succeeded
}

func (rn *previewRun) fail(ctx context.Context, c Claimed, err error) outbox.Outcome {
	dead, failErr := rn.store.FailPreview(ctx, c, err.Error(), rn.opts.MaxAttempts)
	if failErr != nil {
		log.Printf("auto-apply: record preview failure for queue entry %d: %v", c.QueueID, failErr)
	} else if dead {
		log.Printf("auto-apply: queue entry %d (job %d) dead-lettered resolving its preview: %v", c.QueueID, c.JobID, err)
	}
	if failErr == nil && dead {
		return outbox.DeadLettered
	}
	return outbox.Failed
}
