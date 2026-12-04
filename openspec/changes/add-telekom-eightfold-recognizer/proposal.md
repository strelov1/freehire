## Why

A visitor submitted a posting hosted on
`careers.telekom.com/en/jobs/machine-vision-trainee-m-f-d-563465375027473` (board-submission
id 660). Deutsche Telekom's careers site is a vanity host on Eightfold AI, which freehire
already crawls (`eightfold`, from the Microsoft-class adapter) — but the recognizer only
covers vendor-hosted tenants (`<tenant>.eightfold.ai/careers?domain=<tenant domain>`), so the
link fell into the manual-review queue even though the company is crawlable today.

The tenant was live-verified on 2026-12-03: the page names its platform
(`job_source: "eightfold"`, `<span id="job-source">eightfold</span>`) and every apply URL
spells the tenant domain `telekom-growthhub.com`. The careers host's edge
proxy serves pages fine but 403s every `/api` path, so the board is spelled with the
tenant's vendor host `telekom-growthhub.eightfold.ai` — the board the generic eightfold.ai
recognizer already derives for this tenant (and which the catalogue already holds).

## What Changes

- Add a verified-custom-career-host row for `careers.telekom.com` in
  `internal/ingest/atsboard`: a posting link (`/<lang>/jobs/<slug>-<numeric id>`, lang `en`
  or `de`) resolves to `(eightfold, telekom-growthhub.eightfold.ai/telekom-growthhub.com)` with the
  canonical collapsing to the tenant's listing URL
  `https://telekom-growthhub.eightfold.ai/careers?domain=telekom-growthhub.com`.
- No adapter changes: the board string is exactly the `"<host>/<domain>"` form
  `sources/eightfold.go` already parses (`parseEightfoldBoard`); the host selects the API
  base and the domain the `?domain=` parameter. The tenant answers on the newer pcsx list
  (`/api/pcsx/search`), whose auto-detection the adapter already handles.

## Capabilities

### New Capabilities
(none)

### Modified Capabilities
- `link-contributions`: the Supported-ATS board recognition registry gains the verified
  custom careers host `careers.telekom.com` — a posting link on it yields the Eightfold
  board of the Deutsche Telekom tenant, crawlable through the existing adapter.

## Impact

- `internal/ingest/atsboard/board_custom_hosts.go`: one `case` row with the
  live-verification facts, plus the posting-path gate (`telekomJobPath`).
- Positive and negative test cases in `board_recognize_cases3_test.go`.
- No adapter changes (`internal/ingest/sources/eightfold.go` untouched). No new provider
  key, so generated `SOURCE_VALUES` are unchanged. No schema migration.
- Board coverage (`internal/ingest/linksource`) matches a 10+ digit id at the end of a slug
  segment, so importing a careers.telekom.com link finds its posting.
- The board `telekom-growthhub.eightfold.ai/telekom-growthhub.com` is already in the
  catalogue (pending contribution); no `cmd/add-board` run is needed.
