# Design: WorkLLama ATS adapter

## Context

WorkLLama's candidate portal SPA (`<code>.workllama.com/atsuser/...`) is a Vue app whose
anonymous jobs service is mounted on EVERY tenant host and on the platform's shared
`hiring.workllama.com` host alike — the same endpoints answer on both (verified live). Tenants
are addressed by a COMPANY CODE (`MATRIXCARE`): the SPA derives it from its own subdomain, and
every API call takes it as `companyCode`. One tenant portal is replicated to a vanity
candidate-connection storefront on the employer's own domain
(`matrixcarejobs.agscandidateconnection.com`, an ApostropheCMS site whose job pages carry the
numeric posting id `7297834` and whose LD+JSON names the WorkLLama tenant host). That
storefront's pages sit behind an AR/Prisma WAAS firewall refusing plain clients; the WorkLLama
API answers plainly.

Access facts, all verified live 2026-12-07 (MATRIXCARE, re-read consecutively):

- `POST https://hiring.workllama.com/wl-jobs-svc/api/anon/job-posting` with body
  `{"filter":{"companyCode":"MATRIXCARE"},"resultSize":100,"resultPage":1,"keywords":""}` —
  answers `{resultCount, resultPage, resultSize, publishedJobs:[…]}`; 14 postings for
  MatrixCare. `radius` is optional (omitted, 0 and 25 all answer the same 14), so the SPA's
  geo defaults are not needed and the request carries no location at all. A body WITHOUT
  `geoLocation` is required: the SPA's shape with zero lat/long answers the picklist envelope
  with `errorCode "1111"` ("No jobs were found") for the same tenant the minimal body lists —
  the geo filter actively excludes. Empty `keywords:""` is required; a non-empty one filters
  by title.
- The listing rows carry the FULL `jobPostingDescription` HTML (6–13k chars, byte-identical to
  the detail call's), so no per-posting hydration is needed. The crawl requests pages until the first short page.
- `resultSize`/`resultPage` paginate: page 2 at size 5 returns DIFFERENT postings, and a size
  beyond the count returns everything. The SPA asks size 25; the adapter walks pages of 100 to
  the first short page, so completeness is structural (fullBoardListing).
- An unknown companyCode answers HTTP 200 with `errorCode` ABSENT and
  `publishedJobs: []` (count fields absent) — identical to a known tenant with zero postings,
  so a quiet board and a missing one read alike (the catalogue is the authority on what
  exists).
- `GET /wl-jobs-svc/api/anon/job-posting/<id>?companyCode=MATRIXCARE` answers one posting with
  the full description; a posting's canonical SPA address is
  `https://matrixcare.workllama.com/atsuser/jobdetails/<id>` (the trailing slug is optional
  decoration — the bare spelling answers 200, and a WRONG slug answers 200 too, so the slug
  carries no identity).
- Response envelope: `errorCode` present (`"1111"`) means "no jobs for this filter", with
  `publishedJobs` null; success leaves `errorCode` null.

Listing/detail fields (verified on all 14 rows + one detail): `jobPostingId` (numeric),
`jobPostingName`, `jobPostingType`/`jobPostingTypeText` (null on every current MatrixCare row;
`jobTypes` picklist = 01 Full Time, 02 Part Time - Flex, 03 Part Time - Seasonal — "Part Time"
picklists map to part_time), `candidatePlacementTypeText` (Direct Hire / Contract / Contract
To Hire → vocab.EngagementValues: contract_to_hire; Direct Hire and Contract stay unset), `isRemote` (boolean),
`jobPublishDTTM` (epoch ms), `jobPayRateLow`/`jobPayRateHigh`/`jobCurrencyCode`/`jobPayUOMText`
("Year", "Day" → vocab.SalaryPeriodValues), `facility` {city, state, country (ISO-2, spelled
"US")}, `companyName` ("MatrixCare" — the employer's display name, so no placeholder label),
`jobPostingDescription` (HTML).

Existing conventions this design follows (see `internal/ingest/sources/AGENTS.md`,
`internal/ingest/atsboard/AGENTS.md`): the `Job` struct and `FullBoardListing` evidence bar
(`internal/ingest/sources/kit/source.go`, `markers.go`), the board-catalog `(provider, board)`
model, and the custom-career-host recognizer.

## Goals / Non-Goals

**Goals:**
- Crawl any WorkLLama tenant (one board = one company code) into the catalogue with full
  posting detail on each listing page.
- Recognize posting links on the verified vanity portal
  (`matrixcarejobs.agscandidateconnection.com`) for board-contribution intake without
  misfiring on the portal's non-posting pages or the domain's other (unverified) tenant hosts.

**Non-Goals:**
- Recognizing the generic `<code>.workllama.com` shape — while almost every live host is a
  tenant portal, the pattern is not verified (the SPA's own config list names ~91 codes whose
  subdomains mostly do not resolve; vendor properties like `hiring.` and
  `www.workllama.com/matrixcare-privacy-policy/` would each need their own decline case). A
  tenant link arrives as its vanity host or its `*.workllama.com` subdomain and boardresolve
  handles embedded detection; Recognize stays conservative until a tenant URL is submitted.
- Discovering WorkLLama tenants automatically (boards are added one at a time via
  `board_submissions`/`cmd/add-board`).
- Submitting applications through WorkLLama (the apply flow is the SPA's own multi-step
  wizard; no external apply URL is stated).

## Decisions

**Adapter shape: a plain full-catalog Source, no hydration.** The listing carries the
description, so `Fetch` reads pages of 100 until a short page and maps every row to a `Job`;
`FetchNew` is not implemented. Verified live: rows carry 6–13k-char HTML bodies, byte-identical
to the detail call's response, and resultSize beyond the count returns everything, so the
short-page stop is the listing's natural end.

**Board id = the tenant company code (kept as spelled).** The SPA derives it from its own
subdomain, `jobPostingDetail` URLs spell it `matrixcare`, and the API answers upper and lower
case alike (both verified). The board string keeps the subdomain spelling (`matrixcare`); the
adapter sends it upper-cased, and a lower-case URL's board and an upper-case one collapse to
one crawl.

**Pagination to the natural end.** `resultSize:100`, `resultPage:1..` until
`len(publishedJobs) < 100`. The SPA's own size is 25; walking to the first short page proves
the whole catalogue was read (the fullBoardListing bar) without an artificial cap.

**The "no jobs" errorCode is an empty board, unknown code alike.** `errorCode` present (with
`publishedJobs` null) and `publishedJobs: []` both read as zero postings — verified for the
unknown code `NOSUCHCODE99` and for the SPA's geo-mangled request on a live tenant. The
catalogue decides what exists.

**Structured facets only, free text unset.** Employment type maps the `jobTypes` picklist
(01→full_time, 02/03→part_time); unknown → unset. Engagement maps `candidatePlacementTypeText`: “Contract To Hire” → `contract_to_hire`; Direct Hire and plain Contract stay unset. Work mode: `isRemote:true` → "remote" (structured boolean); false states nothing
about hybrid/onsite, so nothing is set. Salary from the stated low/high/currency and the
`jobPayUOMText` word ("Year"→year, "Month"→month, "Day"→day, "Hour"→hour);
unmapped → unset. Country from `facility.country` (ISO-2). Posted from `jobPublishDTTM`
(epoch ms).

**Apply: on-site, always.** WorkLLama's apply is the SPA's own wizard at the same canonical
address the posting URL carries; no external URL is stated anywhere in the API. No extra
request is spent on apply forms.

**Recognizer: one verified vanity host, posting-shaped paths only.** A link on
`matrixcarejobs.agscandidateconnection.com` whose path is `/job/<slug>-<digits>` (at least four digits) resolves to
`(workllama, matrixcare)` with the canonical
`https://matrixcare.workllama.com/atsuser/jobdetails/<digits>` — the same spelling the
catalogue's crawl stores (board `matrixcare` on vendor host `matrixcare.workllama.com`), so a
vanity link and the crawled board are ONE row, never a duplicate contribution. Non-posting
paths (`/`, `/search-jobs`) and every other `*.agscandidateconnection.com` host are declined:
bmo, amazon and the rest are Unicru tenant portals too, but none is verified, and a wrong
board is the expensive direction (the fail-safe rule). When a second portal is verified, it is
one more case naming its own host and code.

## Risks / Trade-offs

- The anon API answers on every tenant host as well as the shared `hiring.` host; the adapter
  pins the shared host so one board address has exactly one request target and a tenant
  host's edge quirks cannot affect the crawl.
- If WorkLLama later requires the geo block the SPA sends, the minimal body may start failing;
  an explicit API error is visible in board health. A successful response with `errorCode "1111"` is recorded as empty, so a sustained drop in listing counts is the signal to inspect the request shape.
- The `errorCode "1111"` reading conflates "tenant exists, no postings" with "no such tenant";
  accepted, because an unknown code also answers `publishedJobs: []` and the catalogue is the
  authority on what exists (same trade as HireBridge's quiet-cid case).
- Only one tenant is verified live today; the platform is large (hourly workforce) and
  submissions will tell.

## Migration Plan

Additive only: a new adapter, one registry line, one recognizer case. No schema changes, no
backfill. The submitted posting's board (workllama/matrixcare) can be added with
`cmd/add-board` after merge.

## Open Questions

- Whether more WorkLLama tenants surface via submissions at meaningful scale (the vanity
  portals are the likely entry point, as this one did).
- Whether the pay UOM picklist carries values beyond Year/Month/Day/Hour in the wild.
