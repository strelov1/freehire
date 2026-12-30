// Package autoapply is the auto-apply queue: Enqueuer creates an attempt for a candidate
// (the use case behind the job page's start route and the MCP auto_apply_start tool), and Run
// drains the queued submission attempts in auto_apply_queue: claim a wave, assemble each
// candidate's known answers, ask the browser-automation sidecar to submit the application,
// and record what happened. The drain is deliberately incurious about ATS specifics: the
// sidecar owns DOM structure, react-select verification, upload confirmation and submission
// text markers. Run only claims what is already there.
package autoapply

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/strelov1/freehire/internal/platform/browseruse"
	"github.com/strelov1/freehire/internal/platform/outbox"
)

// Claimed is one submission attempt leased to this run.
type Claimed struct {
	QueueID int64
	UserID  int64
	JobID   int64
	// Provider is the ATS this posting came from (jobs.source), the sidecar's routing key; same
	// vocabulary as internal/applyform's Provider.
	Provider string
	// ExternalID is the board-namespaced posting id (sources.NamespaceExternalID: "board:id"),
	// which internal/applyform's schema fetchers reuse.
	ExternalID string
	// JobURL is the posting's own address, the page the sidecar opens to scan and fill the
	// application form.
	JobURL string
	// TailoredCVID is the candidate's approved tailored CV for this vacancy. Store.Claim only
	// returns entries that carry one (an approved review is part of the claim predicate), so it
	// is never zero here; internal/api/atsapply renders it to the PDF for the résumé upload.
	TailoredCVID uuid.UUID
	// JobCountries are the posting's ISO 3166-1 alpha-2 codes (jobs.countries), empty when
	// unknown. The sidecar answers a work-authorization question against them; a question
	// that needs them parks when they are empty.
	JobCountries []string
	// ClaimedAt identifies THIS claim of the row: when the lease was taken. It is what
	// Store.Withdraw fences on, so a worker whose lease has since been taken over by another
	// cannot retire the replacement's in-flight attempt.
	ClaimedAt time.Time
}

// UnmappedField is one required question on the job's form that no known answer covers —
// the reason a sidecar attempt parked rather than submitting.
type UnmappedField struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Reason   string `json:"reason"`
	// Options are the form's own choices, listed for a question only the candidate's pick for
	// this posting can answer (internal/api/atsapply's postingAnswer).
	Options []string `json:"options,omitempty"`
}

// SubmitStatus is the sidecar's verdict for one attempt.
type SubmitStatus string

const (
	// StatusApplied means the sidecar submitted the application for real.
	StatusApplied SubmitStatus = "applied"
	// StatusParked means every required question was NOT resolved, so the sidecar
	// touched nothing on the employer's form.
	StatusParked SubmitStatus = "parked"
	// StatusUnconfirmed means the sidecar could not tell whether the employer accepted the
	// application: neither a confirmation nor an explicit refusal appeared. A submission may
	// have gone through (e.g. an Enter-triggered submit, see internal/api/atsapply/fill.go's
	// formStillPresent guard), so it is NOT retried: process dead-letters it immediately, like a
	// lost post-submit record, to keep "never twice".
	StatusUnconfirmed SubmitStatus = "unconfirmed"
	// StatusCaptchaRefused means the board said it could not verify the submission, so no
	// application was created. It is the ONE post-submit outcome safe to retry: every other
	// uncertainty may mean the employer already has the application.
	StatusCaptchaRefused SubmitStatus = "captcha_refused"
	// StatusJobClosed means the board itself reported the posting closed (Greenhouse's
	// error page for a gone token), before anything was filled. Nothing was submitted and
	// nothing the candidate does can reopen it, so process withdraws the attempt — the same
	// act as a cancel — instead of parking it for data nobody can supply or retrying a
	// posting that will not come back.
	StatusJobClosed SubmitStatus = "job_closed"
	// StatusAlreadyApplied means the employer's form answered that an application for this job
	// is already there. Whether this attempt's own press put it there or the candidate applied
	// before is not knowable, so it is recorded as applied, never as sent by us, and never sent
	// again.
	StatusAlreadyApplied SubmitStatus = "already_applied"
)

// captchaMaxAttempts is the retry budget for StatusCaptchaRefused, far more generous than
// the run's ordinary MaxAttempts. An invisible captcha cannot be configured away: nothing
// about the browser setup moved the odds, so success depends on how many times we ask, and
// each ask is free because no application was created. 20 asks against a 5-minute timer is
// about an hour and a half; bounded so a closed posting is eventually reported as given up.
const captchaMaxAttempts = 20

// finalWriteTimeout bounds each write finalWriteContext lets outlive the run.
const finalWriteTimeout = 10 * time.Second

// SidecarResult is what the sidecar returned for one attempt.
type SidecarResult struct {
	Status SubmitStatus
	// Unmapped is set on StatusParked: which required questions stopped the attempt.
	Unmapped []UnmappedField
	// Reason is a short summary of why the attempt parked, independent of the per-field
	// detail in Unmapped (e.g. "captcha required").
	Reason string
	// RetryBudget is how many times THIS sidecar thinks its outcome is worth repeating,
	// overriding the runner's default. Zero means no opinion (the free browser path keeps
	// captchaMaxAttempts); the cloud path names a smaller number because each ask is billed.
	RetryBudget int
}

// SidecarClient submits one application attempt through the browser-automation sidecar. The
// real implementation is internal/atsapply, driving a headless browser in-process; tests use
// a fake. Every ATS-specific decision is made on the other side of this call; this package
// only interprets the verdict.
//
// Submit takes the whole Claimed, like internal/applyform.Fetcher.Fetch, because what a
// submission needs differs by provider (Greenhouse and Ashby key on ExternalID, not JobURL).
type SidecarClient interface {
	Submit(ctx context.Context, c Claimed, answers map[string]string) (SidecarResult, error)
}

// AnswerSource supplies the candidate's known answers for one attempt: identity and
// work-authorization facts. A question with no entry always parks rather than being guessed.
type AnswerSource interface {
	Answers(ctx context.Context, userID int64) (map[string]string, error)
}

// Store is the persistence the runner needs; the real one wraps the generated queries and a
// pool, tests use a fake. The port hides the pool and transactions, not the queue's semantics.
type Store interface {
	// Claim leases up to batch live, unleased attempts.
	Claim(ctx context.Context, batch, leaseSeconds int) ([]Claimed, error)
	// Submit records a successful application and retires the queue entry atomically, composing
	// jobtracking's application write with the queue delete under one transaction/lock so a
	// double-claim cannot double-write.
	Submit(ctx context.Context, c Claimed) error
	// AlreadyApplied records that the employer already holds the candidate's application and
	// retires the queue entry, atomically. Not Submit: this attempt cannot claim it sent it.
	AlreadyApplied(ctx context.Context, c Claimed) error
	// Park records an attempt no known answer could complete, without retrying it — it
	// needs new data, not another try.
	Park(ctx context.Context, queueID int64, unmapped []UnmappedField, reason string) error
	// Fail records a transient failure for one entry; it reports whether it dead-lettered.
	Fail(ctx context.Context, queueID int64, errMsg string, maxAttempts int) (deadLettered bool, err error)
	// FailCaptcha counts a captcha refusal on its own counter, not the ordinary attempts
	// budget. Not Fail with a different maxAttempts: the two would share a column, and the
	// generous captcha budget would spend down the one a transient error depends on. Same
	// separation as RecordAutoApplyPreviewFailure.
	FailCaptcha(ctx context.Context, queueID int64, errMsg string, maxAttempts int) (deadLettered bool, err error)
	// DeadLetterUncertain dead-letters an attempt whose submission may already have
	// reached the employer, and marks it so (auto_apply_queue.submit_uncertain_at). The
	// mark is what keeps a candidate's retry from re-arming it: Fail at its last attempt
	// looks identical to an ordinary exhausted budget, which IS safe to retry.
	DeadLetterUncertain(ctx context.Context, queueID int64, reason string) error
	// Withdraw retires an attempt whose posting the board reported closed, recording the
	// reason in the queue's history. Terminal like a park, but without a row left behind
	// for the candidate to act on. Takes the whole Claimed: it is fenced on ClaimedAt, and
	// must refuse a claim another worker has since taken over.
	Withdraw(ctx context.Context, c Claimed, reason string) error
}

// RunOptions are the per-run knobs, the same shape internal/applyform's RunOptions takes.
type RunOptions struct {
	BatchSize    int
	LeaseSeconds int
	MaxAttempts  int
	Concurrency  int
	MaxPerRun    int
	CallTimeout  time.Duration
}

// RunStats is what the run did.
type RunStats struct {
	Applied int
	// Blocked counts attempts the sidecar could not fully resolve — parked, not failed:
	// nothing was wrong, a required question simply had no known answer yet.
	Blocked int
	Failed  int
	// Deferred counts attempts put back untouched because the paid browser provider refused
	// to serve anyone (an exhausted balance, rate limiting, an outage). No attempt is charged;
	// the next run claims them again once the provider recovers.
	Deferred     int
	DeadLettered int
	// Withdrawn counts attempts retired because the board reported the posting closed.
	// Healthy, like a park: the employer closed the job, nothing here is at fault.
	Withdrawn int
	// AlreadyApplied counts attempts the employer's form turned away as a duplicate, recorded
	// as applied and retired. Healthy, for the same reason.
	AlreadyApplied int
}

// Degraded reports whether a run deserves an alert. A parked attempt is the system
// correctly declining to guess, so it never counts. A dead letter (including a submission
// whose local record was lost), a run that failed everything it touched, or one that had to
// defer work because a dependency is down does — the balance will not top itself up.
func (s RunStats) Degraded() bool {
	// Withdrawn and AlreadyApplied count as healthy outcomes in the total-failure test: the
	// attempt was retired because nothing is left to send, which is the run doing its job. Dead
	// letters and deferrals stay unconditional.
	return s.Deferred > 0 || s.DeadLettered > 0 ||
		(s.Applied == 0 && s.Blocked == 0 && s.Withdrawn == 0 && s.AlreadyApplied == 0 && s.Failed > 0)
}

// Run drains the queue and returns. Claim a wave, resolve each attempt against the
// candidate's known answers through the sidecar, record the outcome, and keep going until a
// wave comes back empty.
func Run(ctx context.Context, s Store, answers AnswerSource, sidecar SidecarClient, opts RunOptions) (RunStats, error) {
	rn := &run{store: s, answers: answers, sidecar: sidecar, opts: opts}
	// Once the provider has refused a run, an empty batch ends RunPool at the next wave
	// boundary: claiming more rows would only lease them for nothing until the provider is
	// back. The wave already claimed still finishes, each in its own process.
	result, err := outbox.RunPool(ctx, &outbox.StopOnCancel[Claimed]{Inner: outbox.ClaimFunc[Claimed](
		func(ctx context.Context, batch, leaseSeconds int) ([]Claimed, error) {
			if rn.unavailable.Load() {
				return nil, nil
			}
			return s.Claim(ctx, batch, leaseSeconds)
		})}, outbox.RunOptions{
		BatchSize:    opts.BatchSize,
		LeaseSeconds: opts.LeaseSeconds,
		Concurrency:  opts.Concurrency,
		MaxPerRun:    opts.MaxPerRun,
	}, rn.process)
	withdrawn, alreadyApplied := int(rn.withdrawn.Load()), int(rn.alreadyApplied.Load())
	stats := RunStats{
		Applied:        result.Succeeded,
		Blocked:        result.Discarded - withdrawn - alreadyApplied,
		Failed:         result.Failed,
		Deferred:       result.Deferred,
		DeadLettered:   result.DeadLettered,
		Withdrawn:      withdrawn,
		AlreadyApplied: alreadyApplied,
	}
	if err != nil {
		return stats, fmt.Errorf("claim auto-apply attempts: %w", err)
	}
	return stats, nil
}

type run struct {
	store   Store
	answers AnswerSource
	sidecar SidecarClient
	opts    RunOptions
	// unavailable is set once the browser-use provider refused a run for a reason that is
	// about the account, not the application (an empty balance). The rest of the current wave
	// is put back untouched and Run claims nothing further. It lives for one run: the next cron
	// firing asks again, which is the backoff. Guarded because RunPool processes a wave
	// concurrently.
	unavailable atomic.Bool
	// withdrawn and alreadyApplied count the attempts retired as closed postings and as
	// duplicates, which outbox tallies as Discarded along with parks; RunStats keeps them apart.
	withdrawn      atomic.Int64
	alreadyApplied atomic.Int64
}

// process resolves one attempt end to end; outbox.RunPool tallies the result. Blocked
// reuses outbox.Discarded ("left the rotation without a retry"); here it means "needs new
// data".
func (rn *run) process(ctx context.Context, c Claimed) outbox.Outcome {
	// Claimed in the same wave as the attempt that drew the provider's refusal. Calling the
	// sidecar again would hit the same empty balance and, before this guard, spend an attempt.
	if rn.unavailable.Load() {
		return outbox.Deferred
	}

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

	result, err := rn.sidecar.Submit(callCtx, c, answers)
	if err != nil {
		// The provider refused to create a run for a reason no retry of THIS application can
		// fix (402 insufficient balance, 429, 503). Nothing touched the employer's form and no
		// run exists, so the attempt is put back untouched: no attempt is charged, the lease
		// expiring makes it claimable again, and the next run resumes once the provider is back.
		// A failure AFTER a run was created never lands here — atsapply reports that as
		// StatusUnconfirmed, which dead-letters below.
		if browseruse.IsUnavailable(err) {
			if rn.unavailable.CompareAndSwap(false, true) {
				log.Printf("auto-apply: browser-use provider unavailable, deferring the rest of this run without charging attempts: %v", err)
			}
			return outbox.Deferred
		}
		return rn.fail(ctx, c, err)
	}

	switch result.Status {
	case StatusApplied:
		return rn.recordApplied(ctx, c)
	case StatusParked:
		if err := rn.store.Park(ctx, c.QueueID, result.Unmapped, result.Reason); err != nil {
			log.Printf("auto-apply: record parked attempt %d (job %d): %v", c.QueueID, c.JobID, err)
		}
		return outbox.Discarded
	case StatusJobClosed:
		return rn.withdraw(ctx, c, result.Reason)
	case StatusAlreadyApplied:
		return rn.recordAlreadyApplied(ctx, c)
	case StatusUnconfirmed:
		return rn.deadLetterImmediately(ctx, c, "submission unconfirmed: neither a confirmation nor a refusal was seen")
	case StatusCaptchaRefused:
		return rn.failCaptcha(ctx, c, result.Reason, result.RetryBudget)
	default:
		return rn.fail(ctx, c, fmt.Errorf("sidecar returned unknown status %q", result.Status))
	}
}

// withdraw retires an attempt whose posting the board reported closed. Like recordApplied,
// the sidecar has already decided; a failed local write must not fall through to Fail, which
// would re-arm the row for a posting that is not there — so it is reported as a failure of
// this run and the row simply stays until the lease expires. Reported to outbox as
// Discarded, which is exactly "left the rotation without a retry"; run.withdrawn keeps it
// apart from a park in RunStats.
func (rn *run) withdraw(ctx context.Context, c Claimed, reason string) outbox.Outcome {
	if err := rn.store.Withdraw(ctx, c, reason); err != nil {
		log.Printf("auto-apply: withdraw closed-posting attempt %d (job %d): %v", c.QueueID, c.JobID, err)
		return outbox.Failed
	}
	rn.withdrawn.Add(1)
	return outbox.Discarded
}

// finalWriteContext is what the write that ends an attempt after a possible submission runs on:
// ctx without its cancellation. A stop signal cancels the run while the sidecar's submission may
// already be with the employer, and a row that write leaves claimable is submitted again by the
// next run. Every other write stays on the run's context: losing one costs a lease and another
// sidecar call, never a second application.
func finalWriteContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), finalWriteTimeout)
}

// recordApplied handles the outcome that must never take the ordinary retry path: the
// sidecar already submitted for real, so a failed local record is not a transient error.
// Fail() would re-arm the row and the sidecar would submit a second time; forcing an
// immediate dead-letter (maxAttempts=1) surfaces it for a human instead.
func (rn *run) recordApplied(ctx context.Context, c Claimed) outbox.Outcome {
	writeCtx, cancel := finalWriteContext(ctx)
	defer cancel()
	err := rn.store.Submit(writeCtx, c)
	if err == nil {
		return outbox.Succeeded
	}
	log.Printf("auto-apply: CRITICAL lost the local record of a real submission for queue entry %d (user %d, job %d): %v", c.QueueID, c.UserID, c.JobID, err)
	return rn.deadLetterImmediately(ctx, c, fmt.Sprintf("submitted but failed to record: %v", err))
}

// recordAlreadyApplied retires an attempt the employer's form turned away as a duplicate. As
// in recordApplied, a press of submit may be behind it, so the write outlives a stop signal and
// a failed one dead-letters instead of re-arming the row.
func (rn *run) recordAlreadyApplied(ctx context.Context, c Claimed) outbox.Outcome {
	writeCtx, cancel := finalWriteContext(ctx)
	defer cancel()
	if err := rn.store.AlreadyApplied(writeCtx, c); err != nil {
		log.Printf("auto-apply: CRITICAL could not record the existing application for queue entry %d (user %d, job %d): %v", c.QueueID, c.UserID, c.JobID, err)
		return rn.deadLetterImmediately(ctx, c, fmt.Sprintf("already applied but failed to record: %v", err))
	}
	rn.alreadyApplied.Add(1)
	return outbox.Discarded
}

// deadLetterImmediately forces a dead-letter rather than spending the retry budget: the
// shared ending where retrying risks a second real submission (a lost record of an application
// the employer holds, an unconfirmed submission). The row never becomes reclaimable; a human
// must look at it.
func (rn *run) deadLetterImmediately(ctx context.Context, c Claimed, reason string) outbox.Outcome {
	writeCtx, cancel := finalWriteContext(ctx)
	defer cancel()
	if failErr := rn.store.DeadLetterUncertain(writeCtx, c.QueueID, reason); failErr != nil {
		// The write that should have made this row terminal failed: it stays claimed, its lease
		// runs out, and a later run could reclaim it as an ordinary attempt, reopening the
		// double-submit risk. CRITICAL because retrying cannot fix it; only a person can block the
		// row before the lease expires.
		log.Printf("auto-apply: CRITICAL could not dead-letter queue entry %d; it stays reclaimable and may submit twice: %v", c.QueueID, failErr)
		return outbox.Failed
	}
	return outbox.DeadLettered
}

// failCaptcha records a captcha refusal against its own budget. Otherwise an ordinary
// failure: the entry stays claimable and running out dead-letters it, which tells the
// candidate we stopped asking.
func (rn *run) failCaptcha(ctx context.Context, c Claimed, boardSaid string, budget int) outbox.Outcome {
	reason := "captcha refused the submission, so no application was created"
	if boardSaid != "" {
		reason = fmt.Sprintf("%s: %s", reason, boardSaid)
	}
	// A sidecar that pays for its own asks names how many are worth making; one that does
	// not keeps the measured default.
	if budget <= 0 {
		budget = captchaMaxAttempts
	}
	dead, failErr := rn.store.FailCaptcha(ctx, c.QueueID, reason, budget)
	if failErr != nil {
		log.Printf("auto-apply: record captcha refusal for queue entry %d: %v", c.QueueID, failErr)
	} else if dead {
		log.Printf("auto-apply: queue entry %d (job %d) dead-lettered after %d captcha refusals: %s", c.QueueID, c.JobID, budget, reason)
	}
	if failErr == nil && dead {
		return outbox.DeadLettered
	}
	return outbox.Failed
}

func (rn *run) fail(ctx context.Context, c Claimed, err error) outbox.Outcome {
	dead, failErr := rn.store.Fail(ctx, c.QueueID, err.Error(), rn.opts.MaxAttempts)
	if failErr != nil {
		log.Printf("auto-apply: record failure for queue entry %d: %v", c.QueueID, failErr)
	} else if dead {
		log.Printf("auto-apply: queue entry %d (job %d) dead-lettered: %v", c.QueueID, c.JobID, err)
	}
	if failErr == nil && dead {
		return outbox.DeadLettered
	}
	return outbox.Failed
}
