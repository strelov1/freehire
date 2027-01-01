# Auto-apply queue-drain conventions

## Scope
Both ends of the `auto_apply_queue`. `Enqueuer` (`enqueue.go`) creates an attempt for a
candidate — the use case behind the job page's start route and the MCP `auto_apply_start`
tool (`internal/api/handler` maps its typed refusals to statuses and sentences). The rest is
the domain logic behind `cmd/auto-apply`: claim a wave of rows, assemble each candidate's
known answers, ask a browser driver to resolve and maybe submit the application, and record
the outcome. Pgx/Fiber-free — `EnqueueStore`, `Allowance`, `Tracker`, `Store`, `AnswerSource`
and `SidecarClient` are ports; `cmd/auto-apply` supplies the real implementations
(`dbStore`, `assemblerAnswerSource`, `internal/api/atsapply.Client`), and `*db.Queries`,
`*plan.Store` and `*jobtracking.Service` satisfy the enqueue ones.

## Always true
- **Submits only when every required question is answered.** `SidecarClient.Submit` returns
  `StatusApplied`, `StatusParked` (with the unmapped reasons) or a verdict that nothing
  here can act on (`StatusJobClosed`, withdrawn; `StatusAlreadyApplied`, recorded and
  retired; `StatusUnconfirmed`, dead-lettered;
  `StatusCaptchaRefused`, retried on its own budget); there is no partial-fill outcome. A required field with no known answer parks the whole attempt — nothing here ever
  guesses.
- **A `Park` is not a retry.** A parked attempt needs new data, not another try — it is
  excluded from reclaim (`blocked_at`) rather than counted against `MaxAttempts`. Only a
  genuine transient failure (`Fail`) spends the retry budget. Once the candidate supplies
  the data, THEY re-arm it (`RetryAutoApplyEntry`, from the drawer or the MCP
  `auto_apply_retry` tool) — nothing in this package ever un-parks a row.
- **A posting the board reported closed is withdrawn, not parked and not failed.**
  `StatusJobClosed` makes `process` call `Store.Withdraw` (both passes: an unreviewed entry
  would otherwise ask the candidate to review a CV for a job that no longer exists), which
  deletes the row and records `cancelled` with the reason in its history — the same act as
  `CancelAutoApplyEntriesForClosedJobs` for a job our own catalogue closed, seen earlier from
  the board itself. A park needs data nobody can supply for a gone job; a `Fail` would spend
  a budget on a posting that will not come back. It counts as healthy (`RunStats.Withdrawn`;
  a withdrawal alongside a transient failure is not "everything failed" in `Degraded`): the
  employer closed the job. A failed withdrawal write is reported as `Failed` and never falls
  through to `Fail`, which would re-arm the row. Like every delete path, it refuses an
  uncertain submission — and, because a claimed row can outlive its lease and be reclaimed
  while a slower worker is still on it, it is **fenced on the claim that produced the
  verdict** (`Claimed.ClaimedAt`): the stale worker's refusal is that same `Failed`, and the
  replacement's in-flight attempt is left alone.
- **An application the employer says it already holds ends the attempt as applied, never
  as sent by us.** `StatusAlreadyApplied` calls `Store.AlreadyApplied`: the job is marked
  applied and the row retired with an `already_applied` event, which the list and the
  assistant show as its own status, not `submitted`. Our own press may or may not be what
  put the application there, so the ledger source is `system`,
  which keeps the "auto-apply submitted" notification from firing, and an earlier applied
  date is kept. A failed write dead-letters, as in `recordApplied`. It counts as healthy
  (`RunStats.AlreadyApplied`).
- **A provider that refuses to serve anyone is deferred, not failed.** When `SidecarClient.Submit`
  errors with a `browseruse.IsUnavailable` error (402 insufficient balance, 429, 503 — all
  before a run exists), `process` returns `outbox.Deferred`: no `Store.Fail`, so no attempt is
  spent, the lease expiring makes the row claimable again, and nothing is reset. The first such
  refusal marks the run and every other attempt in it is put back without calling the sidecar —
  three 402s used to dead-letter every queued application against one empty balance (#5339).
  `RunStats.Deferred` makes that run `Degraded`, so cron alerts: topping up is a human act. The
  next cron firing asks the provider again, which is the whole backoff. A failure AFTER a run
  was created is never classified here — atsapply reports it as `StatusUnconfirmed`.
- **An attempt nobody is tailoring is given up on, not left "tailoring".** The orchestrator
  is started by a best-effort publish, and a run can die between steps; such an entry is
  claimable by neither pass and has no failure to retry. `cmd/auto-apply` marks it
  `tailor_failed` once the pair's newest history event is 6h old
  (`MarkStaleAutoApplyTailoringFailed` — measured from history, not `created_at`, so a
  retried old entry is not failed again mid-run). The candidate or agent then retries it.
- **A failed tailoring is announced by `cmd/auto-apply`, not by the request that failed.** The
  orchestrator retries, so `NotifyAutoApplyTailoringFailed` waits until the entry has stayed
  failed for 30 minutes and then tells the candidate once. The orchestrator's repeated call for
  an entry that already has a tailored CV answers with that CV instead of tailoring again.
  Both depend on the gateway letting the call run: `freehire-ops` gives the tailor route its own
  `proxy_read_timeout`.
- **The history is a trigger, not a call.** `auto_apply_events` (migration 0196) is written
  by a trigger on `auto_apply_queue` from the OLD→NEW diff, so nothing here logs anything:
  a new write path is covered the moment it exists. The three writes the trigger cannot read from a
  diff — a submission's delete, a cancel's delete, and a retry clearing markers — record
  their own event in the same statement (`DeleteAutoApplyEntry`, `CancelAutoApplyEntry`,
  `RetryAutoApplyEntry`). An event never carries `last_error`.
- **Two outcomes are dead-lettered immediately rather than retried normally, both through
  the shared `deadLetterImmediately` (`Store.DeadLetterUncertain`, which also stamps
  `submit_uncertain_at` so a candidate's retry refuses the row — an exhausted ordinary
  budget looks identical by `failed_at` alone, and IS safe to retry):** an application the
  employer holds that fails to record locally (`recordApplied`, when `Store.Submit` errors
  after the sidecar already reported `StatusApplied`, and `recordAlreadyApplied`), and an
  unconfirmed submission (`StatusUnconfirmed` —
  the sidecar pressed submit but could not tell whether the employer accepted it). Both
  share the same reasoning: the ordinary retry path would eventually re-arm the row for
  reclaim and risk calling the browser driver again for a job that may already have been
  applied to, which the "never submit twice" invariant forbids outright. The second case was
  found by code review, not the original design — an earlier version mapped an unconfirmed
  result to a plain `error`, which took the ordinary (retryable) path. `Store.Submit`,
  `Store.AlreadyApplied` and `Store.DeadLetterUncertain` therefore run on
  `finalWriteContext`, which a stop signal does
  not cancel: a deploy can stop the worker while the employer already holds the application,
  and a write refused on the run's ended context leaves the row for the next run to submit.
- **`SidecarClient.Submit` takes the whole `Claimed`, not its individual fields** — mirroring
  `internal/ingest/applyform.Fetcher.Fetch`'s own reasoning: what a submission needs is not the same
  for every provider (Greenhouse/Ashby need `ExternalID`, not just `JobURL`), so the seam
  should not grow a parameter every time a provider needs one more piece of the claim.
- **`AnswerSource` supplies identity/work-authorization facts only (Tier A/B), plus three the
  resolver derives**: `english_level` (base CV's English entry), `work_modes`
  (`location_preferences`) and `relocation_open` (an open relocation preference), in
  `FieldsWithBankedAnswers()` only — never `Fields()`, which marshals into the autofill
  model's prompt; the same call also supplies the banked topic answers, which fill a matching
  question directly. A question outside that set parks unless `internal/api/atsapply`'s own
  drafting fallback answers it (see its AGENTS.md) — `AnswerSource` itself is unaware of drafting either way. **`Claimed.JobCountries`** carries the posting's
  `jobs.countries`: `atsapply.Facts` is built from it in both submit and preview, and an
  "authorized to work in [country]" question parks when it is empty rather than guess. The real
  implementation (`cmd/auto-apply`'s `assemblerAnswerSource`) wraps
  `internal/api/candidateprofile.Assembler`, the same one the browser extension's autofill path
  reads, so a value a person sees in a form and a value this worker resolves against can
  never diverge.
- **`process` always assembles answers before calling `Submit`, even for a row that
  `SidecarClient` will immediately park (Lever's captcha, e.g.) without ever touching them.**
  A known, accepted inefficiency, not an oversight: `answers` is `Submit`'s argument (not a
  lazy source `SidecarClient` could pull from only if it turns out to need them), and
  `process` has no ATS-specific knowledge — deliberately, per `SidecarClient`'s own doc
  comment — so it cannot know in advance which rows will discard the answers unused. Fixing
  this would mean either leaking provider/captcha knowledge into this generic queue-drain
  layer, or reworking `SidecarClient.Submit` to pull answers lazily — both costlier than the
  handful of avoidable DB reads per already-doomed-to-park row that this saves.

- **`Store.Claim` only ever returns a reviewed-and-approved entry.** `Claimed.TailoredCVID`
  is the candidate's approved tailored CV for the vacancy — never the zero value for a row
  this package sees, because the real `Claim` (`ClaimAutoApplyBatch`) requires
  `tailored_cv_id IS NOT NULL AND review_decision = 'approved'` (openspec/changes/
  auto-apply-tailored-resume). An entry with no tailored CV yet, or one the candidate has
  not reviewed, simply sits in the queue unclaimed; a decline parks it the same way an
  unresolved form field does, through its own review endpoint (`internal/api/handler`), not
  through anything in this package.

- **An enqueue-time eligibility gate refuses (or, in shadow mode, only logs) a positively
  mismatched (candidate, job) pair before it ever reaches this package's queue at all.**
  `Enqueuer.Start` (the only creator of `auto_apply_queue` rows, behind both the job page's
  route and the MCP `auto_apply_start` tool) takes the blockers from its `Blockers` port — the
  match surface's `jobBlockers`, which calls `internal/candidate/hardconstraint.Evaluate`, the
  same deterministic, no-I/O evaluator the match-analysis surface already uses advisorily — and
  refuses enqueueing when it reports an unmet `work-authorization` or `location-and-work-mode`
  blocker for the pair. Gated behind `AUTO_APPLY_ELIGIBILITY_ENFORCE` (unset = shadow:
  logs what would have been refused and enqueues anyway), mirroring `internal/ai/plan`'s
  `PLAN_ENFORCE` rollout — a false positive here has an immediate, visible cost for a
  paying candidate, so it earns the same observe-then-enforce caution
  (`openspec/changes/archive/2026-09-06-add-auto-apply-eligibility-gate`). This is entirely upstream of this
  package: `Run`/`process` never see a row this gate refused, and a row it lets through
  with missing evidence on either side is not evidence of ineligibility — the gate,
  like the evaluator it calls, never manufactures a blocker from an absent field.

## How it works
`Run` wires `outbox.RunPool` over `Store.Claim`, mirroring `internal/ingest/applyform`'s own
`cmd/capture-apply-form` runner shape. `process` per claimed item: assemble answers → call
`SidecarClient.Submit` → map the result to `Store.Submit` (success; composes
`LockJob` + `MarkJobApplied` + queue retirement in one transaction, in
`cmd/auto-apply/store.go`) / `Store.Park` (unresolved) / `Store.Fail` (transient error) /
`Store.Withdraw` (the board reported the posting closed; takes the whole `Claimed`).
`RunStats.Degraded` treats a parked or withdrawn attempt as healthy (the system correctly
declined to guess, or the employer closed the job — not faults) — only a dead letter, a
deferral, or a run that failed everything counts.

`Run` only ever claims what is already in `auto_apply_queue`; `Enqueuer.Start` is what puts it
there (the worker's side: `openspec/changes/archive/2026-11-25-auto-apply-worker/design.md`).
