## Why

A visitor submitted a posting hosted on
`jobs.bt.com/BT/job/AI-Architect-Principal/64390-en_GB` (board-submission id 666). BT
Group's careers site is a custom-domain SAP SuccessFactors recruiting-marketing (RMK) hub
serving the group's brands (BT, BTGroup, EE, Openreach; asset id 44ea18da on
`rmkcdn.successfactors.com`), which freehire already crawls (`successfactors`) — but the
recognizer only covers vendor-hosted sites (`*.jobs.hr.cloud.sap`, `*.jobs2web.com`), so
the link fell into the manual-review queue even though the company is crawlable today.

The board was live-verified on 2026-12-04: `GET https://jobs.bt.com/job_sitemap.xml`
lists the whole board (~150 postings across the four tenants), and posting pages — both
the sitemap's `/BT/job/<slug>/<id>/` spelling and the submitted `/BT/job/<slug>/<id>-en_GB`
one — return 200 carrying schema.org JobPosting microdata. This is exactly the input the
`successfactors` adapter reads: the board is the careers host, the listing is the job
sitemap, the details are the pages' microdata, and `sfJobID` extracts the numeric id from
either spelling.

## What Changes

- Add a verified-custom-career-host row for `jobs.bt.com` in `internal/ingest/atsboard`:
  a posting link (`/[tenant/]job/<slug>/<id>`, id numeric with an optional `-xx_XX`
  locale suffix, tenant one of the group's brands or absent) resolves to
  `(successfactors, jobs.bt.com)` with the canonical `https://jobs.bt.com`.
- No adapter changes: the board string is the bare careers-host form
  `sources/successfactors.go` already addresses boards by (it appends
  `/job_sitemap.xml`), the sitemap exists, and the detail pages carry the JobPosting
  microdata its `detail` reader parses.

## Capabilities

### New Capabilities
(none)

### Modified Capabilities
- `link-contributions`: the Supported-ATS board recognition registry gains the verified
  custom careers host `jobs.bt.com` — a posting link on it yields the SuccessFactors board
  of the BT Group hub, crawlable through the existing adapter.

## Impact

- `internal/ingest/atsboard/board_custom_hosts.go`: one `case` row with the
  live-verification facts, plus the posting-path gate (`btJobPath`).
- Positive and negative test cases in `board_recognize_cases3_test.go`.
- No adapter changes (`internal/ingest/sources/successfactors.go` untouched). No new
  provider key, so generated `SOURCE_VALUES` are unchanged. No schema migration.
- Adding the board still needs
  `cmd/add-board --provider=successfactors --board=jobs.bt.com` (manual step, as for every
  recognized link).
