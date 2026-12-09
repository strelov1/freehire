## Why

Greenhouse now asks some applicants for an 8-character security code it emails to them
before it accepts the application. The browser-use agent sees the code field, which is not
in the approved plan, and stops: the attempt parks and the candidate's application is never
sent. On production four approved applications parked this way on a single run on
2026-12-09, six since 2026-11-17.

Candidates who connected their Gmail already let us read their ATS mail (`gmail.readonly`,
Greenhouse is among the curated senders), and the code email arrives within seconds.

## What Changes

- For a Greenhouse application whose candidate has a connected Gmail (status `connected`),
  the agent is told that a security-code prompt after submitting is expected: it leaves the
  field empty and ends its run with a new `NEEDS_EMAIL_CODE` marker, and the run keeps its
  browser open for a few minutes.
- The worker then reads the candidate's Gmail directly (not the 15-minute sync) for
  Greenhouse's "Security code for your application" email that arrived after the run
  started, extracts the code, and starts a follow-up run in the same browser-use session
  that types only that code into the code field and submits.
- No code within the wait, no connected Gmail, or any Gmail error: the attempt parks exactly
  as it does today, with a reason naming the security code. Candidates without a connected
  Gmail get the unchanged task text.
- The code is never logged or stored.

## Capabilities

### Modified Capabilities

- `atsapply-browseruse-fallback`: a Greenhouse security-code prompt is answered from the
  candidate's connected Gmail through a follow-up run in the same session.

## Impact

- `internal/platform/browseruse`: `RunOptions` gains `SessionID` and `KeepAliveSeconds`;
  `RunResult` carries the run's `SessionID`.
- `internal/api/atsapply`: new `EmailCodeSource` port, `NEEDS_EMAIL_CODE` outcome, follow-up
  run; the outer per-attempt deadline default grows to cover the wait and the second run.
- `internal/application/gmailsync`: a security-code finder over the Gmail search API.
- `cmd/auto-apply`: wires the finder when the Google OAuth client and `GMAIL_TOKEN_KEY` are set.
