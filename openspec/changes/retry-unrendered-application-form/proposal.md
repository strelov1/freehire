## Why

Auto-apply parked every Greenhouse posting whose application form did not render within 20
seconds as `unrecognized_form_layout`, a terminal outcome with no retry. On production, 36
queue entries sat parked this way (58 candidate/job pairs since auto-apply launched). Opened
again on 2026-12-08 with the worker's own browser setup, on the worker's own host, 30 of the
33 still-open postings showed their form in under 1.2 seconds. The scanner only ever opens
the platform's hosted form (`job-boards.greenhouse.io/embed/job_app`), so the page is never
an unknown layout: the parks were slow renders on a heavily loaded host, made permanent.

The other 3 open postings, plus one already closed locally, never render a form because the
employer closed them: Greenhouse redirects the embed to `/embed/job_board?for=<board>&error=true`.
They waited out the full 20 seconds and were then mislabelled as a layout problem.

The parked rows stored no URL or page detail, so neither cause could be told apart afterwards.

## What Changes

- A form that never rendered is retried on the ordinary transient-failure budget
  (`AUTO_APPLY_MAX_ATTEMPTS`) and dead-lettered only when every attempt timed out, instead
  of being parked on the first timeout. Its stored error names the page the browser was on.
- A Greenhouse redirect to the closed-posting page is recognised as soon as navigation lands,
  without waiting for the form, and the attempt is withdrawn with the reason `posting_closed`:
  the queue row is deleted and a `cancelled` event records why, the same shape
  `CancelAutoApplyEntriesForClosedJobs` writes. A park would ask the candidate for data
  nobody can supply for a job that no longer exists.
- The closed-posting page is also recognised from the rendered HTML (`postingClosedPage`),
  for a redirect that lands after the location read.
- A reCAPTCHA-gated form still parks with `form_captcha_protected`, unchanged.

## Capabilities

### Modified Capabilities

- `atsapply-unscannable-form-detection`: a form that never rendered is retried rather than
  parked; a closed posting withdraws the attempt with its own reason.

## Impact

- `internal/api/atsapply/browser.go`: `renderedHTML` checks where navigation landed and
  carries the page URL into its error; new `postingClosedURL` and `reasonPostingClosed`.
- `internal/api/atsapply/client.go`: `unscannableFormResult` maps a closed posting to the new
  `autoapply.StatusJobClosed` and parks only a challenge-protected form.
- `internal/application/autoapply`: a new sidecar status `job_closed`; the runner calls
  `Store.Withdraw` for it (both passes). `cmd/auto-apply` implements it with the new
  `WithdrawAutoApplyEntry` query, fenced on the claim that produced the verdict so a worker
  whose lease was taken over cannot retire the attempt now in flight. The Ashby form fetch
  only reports a posting gone on a clean null answer; a GraphQL execution error returned
  with HTTP 200 is a transient failure, since "gone" now deletes the attempt.
- Both the submit pass and the preview pass of `cmd/auto-apply` go through these, so both
  retry. Neither reaches the billed browser-use fallback on a render failure.
- Entries already parked with `unrecognized_form_layout` stay parked; re-arming them is a
  separate production data step.
