## 1. browser-use client

- [x] 1.1 `RunOptions.SessionID` / `KeepAliveSeconds` sent on create; `RunResult.SessionID` read from the run.

## 2. Security-code finder

- [x] 2.1 `gmailsync.ExtractSecurityCode` reads the code from Greenhouse's email (text or HTML).
- [x] 2.2 `gmailsync.SecurityCodes.Find` searches the candidate's Gmail for that email since a
      time, only for a `connected` grant.

## 3. Executor

- [x] 3.1 `EmailCodeSource` port; `WithEmailCodes` on the executor.
- [x] 3.2 Greenhouse task with a connected Gmail asks for `NEEDS_EMAIL_CODE` and keeps the browser alive.
- [x] 3.3 On `NEEDS_EMAIL_CODE`: wait for the code, run the follow-up in the same session, map its outcome.
- [x] 3.4 No code / no Gmail: park with `email_security_code_required`.
- [x] 3.5 Outer per-attempt deadline covers both runs and the wait.

## 4. Wiring

- [x] 4.1 `cmd/auto-apply` builds the finder from the Google OAuth client and `GMAIL_TOKEN_KEY`.
