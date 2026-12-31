# Application-form capture conventions

## Scope
Capturing the application form an ATS published for a posting — the questions a candidate
must answer and the identifiers the platform expects back — and projecting it for display
on the job page. Providers: greenhouse, ashby, workable, lever, dover, teamtailor, manatal. Queue drain is
`cmd/capture-apply-form`; the read is `GET /jobs/:slug/apply-form`
(`internal/api/handler/apply_form.go:25`); wire shapes go to TypeScript via `cmd/gen-contracts`.

## Always true
- **One provider is not captured: `freehire`.** Its rows are the questions a verified
  employer WROTE for a vacancy that takes applications on freehire (`FreehireForm`,
  freehire.go; written by `internal/ingest/employer`). Nothing enqueues such a vacancy for
  capture and nothing re-captures or deletes its row, so it is the one form here whose
  vocabulary is ours — ids are minted `q1…qN` and an option's value is its label. See
  [openspec/changes/add-in-app-apply](../../../openspec/changes/add-in-app-apply).
- **Platform vocabulary is stored VERBATIM** — the opposite of `internal/dict/skilltag` and
  `internal/dict/classify` (form.go:1-22). Field IDs, option values and question text are kept
  exactly as the platform sent them: `question_67165648` is a token to hand back to
  Greenhouse, not a name to interpret, and any mapping of it is loss. The ONE normalized
  thing is `FieldType`, the kind of control (form.go:27-54), and it follows the dict-only
  rule: a word the dictionary does not know yields no type, with `RawType` kept alongside
  so nothing is lost.
- **The store now has the consumer it was built for**: `internal/api/atsapply`'s auto-apply
  submission path reads a captured form to resolve and fill it, and — for a provider with no
  live schema fetcher (Recruitee) — `Client.fetchSchema`'s stored-form fallback reads it as
  the ONLY source (`openspec/changes/archive/2026-11-25-atsapply-recruitee-stored-schema`). display.go remains a
  second, display-only reader wanting almost none of the row: the question text plus one word
  about the answer. It drops hidden/info/demographic/consent controls and folds the standard
  fields (name, email, CV) into one `basics` line, keyed on the identifiers our own mappers
  produce, not on labels (display.go:51-90, 120-166).
- **The question count is the display's required half, counted at index time.**
  `Form.RequiredQuestions` (questions.go) counts the required entries of `ForDisplay`'s
  Questions, so a change to what counts as standard moves the job page's list and the
  `apply_questions` search attribute together. It is NOT stored: `cmd/reindex` and
  `cmd/search-drain` read each batch's payloads (`QuestionCounts`) because `search` sits
  below `ingest` and cannot import this package — so a rule change reaches search with a
  plain reindex, no backfill. No form → no count, never zero. `UpsertApplyForm` queues
  the job into `search_outbox` in the same statement when the payload is new or changed
  and the job is open, canonical and public, so a capture made after indexing reaches
  search without waiting for the rebuild; an identical rewrite (Recruitee, every crawl)
  queues nothing. Workable carries TWO employer markers — `QA_` per job, `CA_` per
  account — and missing the second filed account-wide questions among the basics.
- **One registry map sits behind both gate and drain.** `fetcherFor` (fetch.go:78-83) backs
  both the ingest enqueue gate (`NeedsRequestCapture`, fetch.go:70-73) and the worker's
  fetcher set, so the two cannot drift into a queue full of undrainable work; a test holds
  them to it. Recruitee's form arrives free with the crawl and is written directly at
  ingest (`cmd/ingest/store.go:168` `SaveWithApplyForm`), never queued.
- **404 → `ErrPostingGone` → discard, not retry** (fetch.go:14-38). Across a backlog of a
  quarter-million postings there are thousands the employer took down; retried, each burns
  its attempts and dead-letters, and a queue steadily accumulating dead letters is
  indistinguishable from a broken one. Ashby reports an absent posting as 200 + null, which
  is converted to `ErrPostingGone` too (fetch.go:237-242) — but only when the response
  carries no GraphQL `errors`. A null field WITH execution errors is an upstream failure
  answered 200, and is an ordinary retryable error: `ErrPostingGone` is acted on
  destructively downstream (auto-apply withdraws the attempt), so it must mean only a
  confirmed closure.
- **429 → defer, not fail.** A rate limit says nothing about the posting, so the capture
  that drew it is put back with no attempt charged (`outbox.Deferred`), the rest of that
  wave's captures from the same provider are deferred without a request, and every later
  claim in the run skips the provider (`skip_sources` in `ClaimApplyFormBatch`). The next
  run asks again — that is the backoff. Counted as a failure, Workable's throttling
  dead-lettered ~7k good captures on 2026-10-18 in three hourly runs.
- **A Recruitee form's "Legal Agreements" are on the offer page only.** The offers API the
  crawl reads states none of them, so the stored form lacks them. `PageFields`
  (recruitee_agreements.go) reads them off the posting page when an application is prepared
  (`internal/api/atsapply`); they are never stored.
- **Lever needs the posting's own URL.** A posting lives on exactly one of two regional
  hosts and the wrong one answers 404 — the same code as a deleted posting — so the region
  cannot be discovered by trying and is read from the stored URL (fetch.go:142-159;
  runner.go:21-25).
- **Teamtailor's form is a rendered page on the posting's own host.** The page at the
  posting URL plus `/applications/new` is the schema: `FromTeamtailor` reads
  `<form id="job-application-form">` (teamtailor.go), and `TeamtailorFormURL` derives the
  address from the stored URL because a posting lives on a company's own domain as often as
  on a `*.teamtailor.com` one. Hidden inputs are dropped (each question block carries two
  bookkeeping ones), except a dropzone's own URL input, which is also disabled and is the
  only server-rendered trace of the résumé upload. Employer questions are marked by
  `candidate[answers_attributes]`; everything else is the standard application, and that is
  the marker `isStandard` reads, the same inverted rule as Lever and Workable.
- **Manatal's questions are JSON behind a page.** The apply page (`/<tenant>/job/<hash>/apply`
  on careers-page.com, `ManatalFormURL`) is a Vue form that loads its fields from
  `/api/v1.0/jobs/<id>/application-form/`, keyed by a numeric job id only that page carries
  (`selectedJobId`; the posting URL and external id hold the hash). So a capture is two
  requests, and the page also says whether the tenant requires its terms box
  (`isTCPPRequired`), which the endpoint never lists and the capture adds as
  `terms_and_condition`. The endpoint's own kinds are not the controls: the page renders some
  built-ins by slug (the notice period and years of experience as selects of its own
  constants, the salary as a figure with currency and pay-period selects beside it), and pads
  text and number fields with an "Option 1" choice — `manatalControl` follows the page
  template's order. A candidate field is named by its slug, which survives tenants
  relabelling it (the built-in `description` is the cover letter on one form and "Skills" on
  another, so it is not a standard field); the résumé is `resume`; the rest keep their
  numeric ids, which is also the name the page submits every field under (manatal.go).
- **`RunStats.Degraded` deliberately rejects the shared `worker.ExitCode` rule**
  (runner.go:90-105). This worker issues hundreds of thousands of requests to other
  companies' APIs, where a handful of transient failures per run is the healthy shape
  (first production run measured 10 in 2490). Only dead letters — work abandoned — or a run
  that captured nothing while failing deserve an alert.
- **`MaxPerRun` exists because nothing holds a flock.** systemd `Type=oneshot` is the only
  anti-stacking mechanism, so an unbounded run over the ~185k backlog works for hours while
  every scheduled firing behind it is silently dropped (runner.go:55-64;
  internal/platform/config/applyform.go:23-28).
- **`Transport` and `statusCoder` are declared here** (fetch.go:27, 46-53) because
  `internal/ingest/sources` imports THIS package (its Recruitee adapter yields a form) — the
  dependency cannot run both ways. The real `sources.Client` satisfies `Transport`
  structurally, so the worker passes the same client the crawl uses.

## How it works
`cmd/ingest` enqueues a capture when `applyform.NeedsRequestCapture(source)`. `cmd/capture-apply-form`
runs `applyform.Run`, which delegates the claim/process loop to `outbox.RunPool`: claim a leased
wave, fetch each posting's form through its provider fetcher, and `Save` — which stores the
form and retires the queue entry atomically, so a capture cannot be both stored and left
queued. Tunables: `APPLY_FORM_BATCH_SIZE` (200), `_LEASE_SECONDS` (300, floored to the call
timeout so an in-flight capture is never re-claimed), `_MAX_ATTEMPTS` (3), `_CONCURRENCY`
(4), `_MAX_PER_RUN` (5000), `_CALL_TIMEOUT_SECONDS` (20) — internal/platform/config/applyform.go:29-53.
