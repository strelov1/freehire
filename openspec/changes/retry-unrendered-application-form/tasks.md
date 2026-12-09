## 1. Closed postings

- [x] 1.1 `postingClosedURL`: Greenhouse's `/embed/job_board?...&error=true` on the platform's
      own hosts (job-boards and the EU host) only.
- [x] 1.2 `renderedHTML` checks the landed location right after navigation and returns a
      `posting_closed` unscannable error without waiting for the form; the timeout path
      classifies a late redirect the same way.
- [x] 1.3 `postingClosedPage`: the closed-posting page recognised from the rendered HTML
      (`/embed/job_board?` together with `error=true`), fixture-tested; a bare sentence about a
      job being unavailable is deliberately not a footprint.
- [x] 1.4 A closed posting withdraws the attempt (`autoapply.StatusJobClosed`, `Store.Withdraw`,
      `WithdrawAutoApplyEntry`) in both passes; an uncertain submission is never withdrawn;
      the delete is fenced on the producing claim (`Claimed.ClaimedAt`).
- [x] 1.5 The closed-posting footprint in page HTML counts only on Greenhouse's own hosts.
- [x] 1.6 Ashby: a null posting WITH GraphQL `errors` is a transient error, not `ErrPostingGone`.
- [x] 1.7 A withdrawal counts as healthy in `RunStats.Degraded` / `PreviewStats.Degraded`.
      Integration test covers the delete, the event and the refusal.

## 2. Retry a form that never rendered

- [x] 2.1 `unscannableFormResult` parks `form_captcha_protected` only, maps `posting_closed` to
      `job_closed`, and leaves `unrecognized_form_layout` an ordinary error for the runner's
      retry budget.
- [x] 2.2 The unscannable error names the page URL so the stored `last_error` shows it.
- [x] 2.3 Unit tests for the URL matcher, the classifier, the error text and the park/retry split.
- [x] 2.4 Withdraw a posting the schema fetch reports gone (404) in Submit and the preview path
