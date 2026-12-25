## Why

A visitor submitted a posting hosted on a vanity candidate-connection portal
(`matrixcarejobs.agscandidateconnection.com`), the public job site of MatrixCare (symplr
Recruiting, ex-HealthcareSource). The site is an ApostropheCMS storefront replicating postings
from WorkLLama (`matrixcare.workllama.com`), a multi-tenant hourly-workforce ATS freehire's
catalogue does not crawl at all today: no `atsboard` recognizer, no `internal/ingest/sources`
adapter. The storefront's job pages sit behind an AR/Prisma WAAS firewall that refuses plain
clients, but the WorkLLama jobs service the portal replicates from answers keyless on the
vendor's shared host: `POST /wl-jobs-svc/api/anon/job-posting` with
`{filter:{companyCode,radius}}` lists a tenant's whole open catalogue in one response WITH the
full HTML description (no pagination, nothing to hydrate), and
`GET /wl-jobs-svc/api/anon/job-posting/<id>?companyCode=` returns one posting — both verified
live on 2026-12-07 against the MATRIXCARE tenant (14 postings), re-read consecutively. That
makes it a straightforward boarded-ATS addition alongside greenhouse/ashby/lever.

## What Changes

- Add a new `workllama` ingest source adapter (`internal/ingest/sources`) that, given a board
  id (the tenant's company code, e.g. `MATRIXCARE`), lists that tenant's postings via
  `POST https://hiring.workllama.com/wl-jobs-svc/api/anon/job-posting` and reads one posting's
  detail via `GET .../anon/job-posting/<id>?companyCode=<board>`. The listing carries the
  description, so there is no hydration pass; the detail call exists to resolve a single
  posting (the shape `boardresolve`-style flows need) and is verified, not crawled per posting.
- Add an `atsboard` recognizer so a posting link on the verified vanity portal
  `matrixcarejobs.agscandidateconnection.com/job/<slug>-<id>` resolves to
  `(workllama, matrixcare)` — the board is the tenant code spelled as the tenant's own
  `*.workllama.com` subdomain, so the link's vanity host and the crawlable board collapse to
  one. The portal's non-posting pages and every other `*.agscandidateconnection.com` host are
  declined.
- Register `workllama` in the provider registry and regenerate the web contracts'
  `SOURCE_VALUES`.

## Capabilities

### New Capabilities
- `workllama-source`: crawling WorkLLama-hosted candidate portals into the job catalogue via
  WorkLLama's public `wl-jobs-svc` anonymous JSON API (companyCode-scoped listing with
  descriptions, per-posting detail, posting normalization).

### Modified Capabilities
(none — `board-harvest`'s existing requirements already cover "one more recognized platform";
only its recognizer registry gains an entry, no requirement changes)

## Impact

- `internal/ingest/sources/workllama.go` (new adapter) + one registration line in
  `internal/ingest/sources/registry.go` + `internal/ingest/sources/providers/workllama.md`.
- `internal/ingest/atsboard/board_custom_hosts.go` (new recognizer case) + test cases.
- Generated source-facet values (`contracts.ts` / `SOURCE_VALUES`) regenerated, not hand-edited.
- No schema migration expected — WorkLLama fits the existing `jobs`/`boards` shapes.
