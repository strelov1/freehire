## 1. Closed postings

- [x] 1.1 `postingClosedURL`: Greenhouse's `/embed/job_board?...&error=true` on the platform's
      own hosts (job-boards and the EU host) only.
- [x] 1.2 `renderedHTML` checks the landed location right after navigation and returns a
      `posting_closed` unscannable error without waiting for the form; the timeout path
      classifies a late redirect the same way.

## 2. Retry a form that never rendered

- [x] 2.1 `unscannableFormResult` parks `form_captcha_protected` and `posting_closed` only;
      `unrecognized_form_layout` stays an ordinary error for the runner's retry budget.
- [x] 2.2 The unscannable error names the page URL so the stored `last_error` shows it.
- [x] 2.3 Unit tests for the URL matcher, the classifier, the error text and the park/retry split.
- [x] 2.4 Park a posting the schema fetch reports gone (404) in Submit and both preview paths
