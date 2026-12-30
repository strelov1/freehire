# The browser-use.com cloud agent backend

Part of [`AGENT-REFERENCE.md`](AGENT-REFERENCE.md). Moved here unchanged when that file
reached the size limit.

**Every submission now goes through a second backend, the browser-use.com cloud agent API** (`browseruse_fill.go`,
`openspec/changes/archive/2026-09-07-add-browseruse-atsapply-fallback`). This does not reopen the
chromedp-vs-sidecar decision in the index — it is a plain HTTP client (`internal/platform/browseruse`), no second language or
process, called only via `Client.WithBrowserUse`. Scope is deliberately narrow:
- **`browserUseProviders` is Ashby, Workable, Recruitee, Teamtailor, Manatal, Lever and Greenhouse;
  `fillProviders` is empty.** Ashby, Workable, Recruitee, Teamtailor and Manatal have no chromedp fill
  path at all. Lever (2026-09-10)
  and Greenhouse (2026-10-25) have one and were moved anyway: this host's Chrome lost their
  invisible captchas most of the time, and it submitted every candidate's application from
  the host's own address. Their DOM is still scanned here first, so a field the platform API
  never declares (Greenhouse's `country`) reaches the plan the agent is handed. A white-label (unrecognized-layout) Greenhouse posting has
  no `MergedField` schema to build a `Plan` from in the first place, since chromedp's own
  DOM scan is what failed there; a posting with a detected reCAPTCHA footprint
  parks with `reasonCaptchaProtected` before the executor — that would be an attempt to bypass a
  platform's bot protection, not this backend's purpose.
  **Recruitee is handed its posting URL unchanged.** Its form is on the posting page itself:
  three open live postings (a `*.recruitee.com` board and a custom careers domain) all
  answered 200 with no redirect and `<form id="offer-application-form">`, so it needs no
  `formLayout` and no URL derivation — `agentTargetURL` returns `claimed.JobURL`.
  Its schema is the form the ingest crawl stored (`fetchSchema`'s stored-form fallback in
  [AGENT-REFERENCE.md](AGENT-REFERENCE.md)), possibly stale: the agent is told to stop rather
  than touch a field it was not given, so a form that gained a required question parks. Before
  2026-11-27 a fully-resolved `Plan` parked with `reasonSubmissionNotImplemented`. Drafting and
  its paid-plan check now run for it too.
  **Ashby is sent to its posting page on `jobs.ashbyhq.com`, rebuilt from the posting id**
  (`ashbyPostingPage`). The form is on that page, but the stored URL can be the employer's own
  careers page: ingest moves it there when the board's Ashby-hosted site is off
  ([Ashby provider notes](../../ingest/sources/providers/ashby.md)). The agent carries the
  applicant's answers and résumé, so it opens Ashby's page; on such a board that answers 404
  and the attempt fails, as it did before the link moved.
  **Teamtailor is sent to its form page, derived from the posting's own URL.** Its form is a
  separate server-rendered page (`<form id="job-application-form">`) at the posting URL plus
  `/applications/new`, on whatever host serves the posting — a company's own domain as often
  as a `*.teamtailor.com` one — so there is no `formLayout` and `agentTargetURL` calls
  `applyform.TeamtailorFormURL`, which refuses a posting whose URL is not its own `/jobs/<id>`
  address rather than deriving a form page for some other posting (that is a second,
  unneeded place a stale link could send a real application). It has no chromedp path and
  needs none of this host's own address: no captcha was measured on a live apply page
  (2026-12-09, one tenant). Its schema comes from that page's markup through the registered
  fetcher, so a résumé upload is resolved as for Greenhouse. **This route depends on
  `optionLabelFor` (above): its radios and checkboxes submit numeric ids and `true`/`false`,
  not the text a candidate reads.**
  **Manatal is sent to its apply page**, `/<tenant>/job/<hash>/apply` on careers-page.com,
  derived by `applyform.ManatalFormURL` from the posting's own URL with the same refusal of a
  URL that is not this posting's. Its schema comes from the form endpoint behind that page
  through the registered fetcher (no captcha and no WAF challenge on 117 live forms, from this
  host's network or a home one, 2026-12-16). The built-ins resolve by slug (`full_name`,
  `email`, `phone_number`, `current_notice_period`, `expected_salary`), so a tenant's own
  label for them does not matter, and the terms box resolves from the standing privacy
  consent. Two of its controls are more than their figure: the notice period is a select of
  durations, matched on the duration a stated count of days stands for ("0 days" is
  "Immediately"; a count it does not offer parks rather than being rounded), and a salary is
  a number input with a currency select and a pay-period select beside it that start on the
  platform's first currency and on Hourly. That salary resolves only from a stated value
  naming one currency, one pay period and one figure, the agent is told what to pick in both
  selects, and the model never drafts it (`salary_units.go`). Nationalities, languages and
  industries are selects whose options the page loads from further endpoints that a capture
  does not read, so a value for them is the candidate's own words for the agent to find.
- **Only an already fully-resolved `Plan`** (`Plan.FullyResolved()`) — this backend is
  handed exact field values to type and never a decision about what to answer. Every
  invariant `resolve.go`/`draft.go`/`sensitive.go`/`geography.go` already enforce (never
  guess, sensitive-keyword gate, geography park) stays entirely upstream of this backend,
  unchanged and unbypassed — it only ever executes what they already decided. **A résumé
  field no longer disqualifies a plan** (`resolve.go`'s own invariant guarantees any
  `Kind=="file"` field reaching a fully-resolved `Plan` IS the approved résumé, never an
  arbitrary upload — see `resolveOne`): `attachResumeIfPresent` uploads the same rendered
  PDF `Client.attachApprovedResume` already produces for the Greenhouse path into a fresh,
  per-attempt browser-use workspace (`CreateWorkspace`/`RequestFileUpload`/`UploadFile`,
  deleted again once the run ends — a résumé is candidate PII and outlives no attempt it
  was rendered for), and `buildTask` points the agent at it by field id/label rather than
  printing the local temp path a cloud VM could never read. The agent still never decides
  WHICH file to use or what a field's value is — it only attaches the one file this backend
  already resolved and already rendered.
- **Confirmation is a strict marker, never inferred from narrative text.** `buildTask`
  requires the agent's report to end in exactly one of `CONFIRMED: <text>` /
  `ALREADY_APPLIED: <message>` / `UNCONFIRMED` / `PARKED: <label> | <why>`; `parseOutcome` treats anything else — including a marker not on
  the report's own last line — as unconfirmed, the same "ambiguous means not confirmed" rule
  chromedp's own `fillAndSubmit` already follows for `StatusUnconfirmed`. `ALREADY_APPLIED`
  (the site says an application for this job is already there) becomes
  `StatusAlreadyApplied` only from that marker: a form question about earlier applications
  uses the same words.
- **A value is changed in FORMAT only, never in meaning, and only inside `buildTask`**, so
  `Resolve`'s output — the preview the candidate approves — keeps the stated value. The rules
  (E.164 phone from the profile's own location, a bare figure for a number input, a
  multi-city location's first city, same-city autocomplete) are documented on `taskValue`
  (`browseruse_task_values.go`). Two of them are bounded by "never guess": a phone is rewritten
  to E.164 only when it OPENS WITH the profile country's trunk digit (residence is not evidence
  of a number's country), and a number input is handed its stated currency so the agent parks if
  the field's differs, since no label's currency is parsed here.
- **Greenhouse's emailed security code is answered only from a connected Gmail**
  (`browseruse_email_code.go`, `openspec/changes/greenhouse-email-security-code`). When the
  candidate's grant is `connected` and consented to `gmail.readonly`, the task adds a fourth
  marker, `NEEDS_EMAIL_CODE`, and a 10-minute `keepAlive`: the agent stops on the code prompt
  without typing, the worker reads the code from Gmail directly (`gmailsync.SecurityCodes`,
  anchored on the email's own sentence, never "any 8-character token"), and a follow-up run
  in the same session types only that code and submits. Nothing is submitted before the code
  is entered, so every miss (no grant, no email within 3 minutes, a Gmail error, a follow-up
  that browser-use definitely refused) parks; a follow-up whose creation answer was lost is
  unconfirmed. Without such a grant, or while another code-aware attempt of the same
  candidate is in flight (the emails do not name the application), the task text is
  unchanged. The session is ended once its run is over and nothing more will use it, so the
  kept-alive browser stops billing. The code is never logged nor kept in a parked reason.
  The outer deadline (`AUTO_APPLY_CALL_TIMEOUT_SECONDS`, 1200s) must outlast
  `browserUseAttemptBudget`, the run plus the wait plus the follow-up.
- **Ships OFF by default** (`AUTO_APPLY_BROWSERUSE_ENFORCE`, a plain per-call env read, not
  memoized — memoizing would freeze whichever value the first call saw for the rest of the
  process, breaking `t.Setenv`-based tests the same way `add-auto-apply-eligibility-gate`'s
  earlier `sync.OnceValue` mistake did). Unset/shadow logs what would have been attempted
  and still parks — no execution ever runs in shadow mode, so there is no cost to observe
  beyond the log line's own count. A separate `runSpendGuard`
  (`AUTO_APPLY_BROWSERUSE_RUN_CAP_USD`) bounds aggregate spend, on top of the v4 API's own
  hard per-run `maxCostUsd` cap — but despite the name, this is a **per cmd/auto-apply
  process invocation** cap, not a calendar-day one (a fresh guard is built on every
  invocation; nothing persists spend across runs), and it is a soft, best-effort check
  (concurrent executions can both pass it before either records its cost), not a hard
  ledger. Found by code review: treat the daily-sounding framing with that in mind until
  it grows persisted state.
