## Why

A visitor submitted a posting hosted on HireBridge
(`recruit.hirebridge.com/v3/CareerCenter/v2/details.aspx`), an ASP.NET applicant-tracking
platform freehire's catalogue does not crawl at all today: no `atsboard` recognizer, no
`internal/ingest/sources` adapter. The career-center pages themselves sit behind an Azure
Front Door WAF that refuses the datacenter IP, but the JSON API the pages load over XHR lives
on its own host (`hbapi.hirebridge.com`) and answers plainly: the listing returns a tenant's
whole open catalogue in one response, and the per-posting detail carries the full HTML
description — verified live on 2026-12-04 against the `7866` (Applause, 4,339 postings listed)
and `7645` tenants, re-read consecutively. That makes it a straightforward boarded-ATS addition
alongside greenhouse/ashby/lever.

## What Changes

- Add a new `hirebridge` ingest source adapter (`internal/ingest/sources`) that, given a board
  id (the numeric `cid` company id), lists that company's postings via
  `GET https://hbapi.hirebridge.com/careercenter/v2/GetJobListings?cid=<board>&language=&nodesc=1`
  and hydrates each unseen posting with its full detail (HTML description) via
  `GET .../GetJobsWithDetails?cid=<board>&jid=<id>&locvalue=<loc>&language=`. Both bodies are
  JSON-encoded a second time and are decoded twice.
- Add an `atsboard` recognizer so `recruit.hirebridge.com/...?cid=<id>` (the board listing and
  the `details.aspx` posting shape) resolves to `(hirebridge, <cid>)`; links without a `cid`
  (the bare `details.aspx` the submission carried) are declined.
- Register `hirebridge` in the provider registry and regenerate the web contracts'
  `SOURCE_VALUES`.

## Capabilities

### New Capabilities
- `hirebridge-source`: crawling HireBridge-hosted career centers into the job catalogue via
  HireBridge's public `hbapi.hirebridge.com` JSON API (cid-scoped listing, per-posting detail
  hydration, posting normalization).

### Modified Capabilities
(none — `board-harvest`'s existing requirements already cover "one more recognized platform";
only its recognizer registry gains an entry, no requirement changes)

## Impact

- `internal/ingest/sources/hirebridge.go` (new adapter) + one registration line in
  `internal/ingest/sources/registry.go`.
- `internal/ingest/atsboard/board_hosts_a.go` (new recognizer row) +
  `internal/ingest/atsboard/board_tables.go` (`queryBoards` entry).
- Generated source-facet values (`contracts.ts` / `SOURCE_VALUES`) regenerated, not hand-edited.
- No schema migration expected — HireBridge fits the existing `jobs`/`boards` shapes.
