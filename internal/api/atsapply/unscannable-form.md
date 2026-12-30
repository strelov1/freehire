# Unscannable application forms: the three verdicts

Part of the ATS browser-driver conventions ([AGENT-REFERENCE.md](AGENT-REFERENCE.md)). What
`renderedHTML` (`browser.go`) concludes when a posting's known form selector never appeared,
and what the runner does with each conclusion.

**A posting whose form cannot be scanned gets a named verdict instead of an error — three
of them, one per cause.** `ScanForm`'s selector comes from the layout, and Greenhouse's
(`#application-form`) only ever matched the vanilla `job-boards.greenhouse.io` template.
`renderedHTML` (`browser.go`) waits the full, unchanged `pageLoadTimeout` for the known
selector and only then — not before — spends an ADDITIONAL `classifyTimeout` capturing the
page's current HTML and classifying it (`classifyUnscannableForm`, pure and fixture-tested,
no live browser needed):
1. **A closed posting → `StatusJobClosed`, and the attempt is WITHDRAWN.** Greenhouse
   answers a gone token with a redirect to `/embed/job_board?for=<board>&error=true`
   (`postingClosedURL`, matched on the platform's own hosts only), or — when that redirect
   lands after the location read — with the error page itself, recognised by its embedded
   data naming that same URL (`postingClosedPage`). The schema fetch and the posting's own
   page tell the same fact before any browser opens (below). Nothing was submitted and nothing
   the candidate does can reopen the job, so a
   park would ask for data nobody can supply: the runner calls `Store.Withdraw`
   (`WithdrawAutoApplyEntry`), which deletes the row and records `cancelled` with the
   reason — the event `CancelAutoApplyEntriesForClosedJobs` already writes when our own
   catalogue closes the job. **A park is for missing answers; a withdrawal is for a job
   that is gone.** An uncertain submission is never withdrawn, for `CancelAutoApplyEntry`'s
   reason, and the withdrawal is fenced on the claim that produced the verdict, so a worker
   whose lease was taken over cannot retire the attempt now in flight (see
   `WithdrawAutoApplyEntry`).
   The same fact from the schema fetch: `applyform.ErrPostingGone` means the platform
   confirmed the posting is gone. For Ashby that is 200 + a null posting with **no GraphQL
   `errors`**; a null WITH execution errors is an upstream failure and a transient error,
   never a closure. A stored form still stands in while the posting's own page answers
   (`checkPostingPage`, where a bot challenge is not a "gone"): a form API that moved would
   answer "gone" for every posting. Recruitee has no fetch to ask, so its page alone decides,
   on every submission. Where a removed posting redirects instead of answering 404
   (Workable), the stored form stands and the agent is sent.
   The live error page is an empty React shell whose message renders client-side, so
   there is no sentence to match — and a bare "no longer available" is ordinary copy on
   careers pages, where a false positive would withdraw a live application. Text is
   deliberately not a footprint. The footprint is evidence only on Greenhouse's own hosts
   (`greenhousePage`, the same pair `postingClosedURL` accepts); the same text on any other
   page is not a closure. Lever redirects nowhere: a gone posting is a 404 page titled "Not
   found" saying the job "might have closed, or it has been removed" (`leverClosedPage`, on
   Lever's two hosts, both texts together).
2. **A reCAPTCHA-gated form → `StatusParked` with `form_captcha_protected`.**
   `"recaptcha"` appearing anywhere in the page's HTML (an unscoped substring search, not
   parsed against a specific iframe/script element — see `hasRecaptchaMarker`'s doc
   comment for why) maps to `reasonCaptchaProtected`.
3. **Otherwise a vanilla-template page whose selector simply did not appear in time → a
   plain error**, so `internal/application/autoapply`'s runner spends its transient-failure
   retry/dead-letter budget on it and never parks it. Prod data (2026-12-08): 31 of 36
   `unrecognized_form_layout` parks were postings whose embed page returned a live form on a
   later curl — slow renders, not layouts. The park was permanent and asked the candidate
   for nothing they could give.

**Classification time must stay strictly additive, never subtracted from the selector
wait.** An earlier cut shortened the selector wait to make room for classification inside
the same overall budget, and that intermittently misclassified an ordinary, fully-scannable
vanilla-template posting as `unrecognized_form_layout` under real load — every fillable
posting quietly loses reliability margin. If `unrecognized_form_layout` dead letters ever
spike among providers that were previously filling fine, treat it as a possible regression in
the vanilla template's own DOM shape (or this detection itself), not as expected background
noise. See `openspec/changes/archive/2026-09-02-auto-apply-whitelabel-greenhouse`.
Scope stays detection-only: this does not add fill/submit coverage for a white-label
domain's own bespoke form — an attempt still parks when its layout IS eventually recognized
as "just not ours to fill" only if a reCAPTCHA is what stopped it; without one it now
retries, and dead-letters, rather than parking. Re-arming the 36 existing parks is a
one-off data step in the PR that shipped this.
