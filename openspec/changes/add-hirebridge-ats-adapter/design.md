## Context

HireBridge (recruit.hirebridge.com) serves every tenant career center from one ASP.NET host
under `?cid=<numeric company id>`: the listing is `/v3/CareerCenter/v2/` and each posting is
`/v3/CareerCenter/v2/details.aspx?cid=<board>&jid=<posting>&locvalue=<location id>` — the same
shape Paycor's `clientId` portals take. Two access facts shaped the design, both verified live
2026-12-04:

- The career-center host's API paths answer 403 with an empty body to a plain client (Azure
  Front Door WAF; the pages themselves are served). This is why the platform first read as
  "blocked" during triage.
- The JSON API the pages load over XHR lives on its own host,
  `https://hbapi.hirebridge.com/careercenter/v2`, and answers 200 to a plain client, no token,
  no key:
  - `GET /GetJobListings?cid=<board>&language=&nodesc=1` — every open posting in one response
    (Applause cid=7866: 4,339 rows; a known-but-empty cid and an unknown one both answer `[]`).
    Without `nodesc=1` the endpoint returns one posting per response, so the flag is required.
    The JavaScript batch-walks with `startrow`/`endrow`, but the API ignores them (4,339 rows
    came back regardless); there is nothing to paginate.
  - `GET /GetJobsWithDetails?cid=<board>&jid=<id>&locvalue=<loc>&language=` — one posting's
    detail; `locvalue` and `language` are optional (a missing or empty one changes nothing).
    An unknown jid answers an empty array.
  - Both bodies are JSON-encoded a SECOND time — an ASP.NET layer quotes the JSON payload as a
    string inside an outer JSON document — so they are decoded twice.

Listing fields: `joblistid` (the posting id), `jobtitle`, `companyid`/`companyname` (the board's
own employer name, so no placeholder label is needed), `locations` ("Germany-Berlin"),
`jobloccountry` (ISO-2), `jobtypename` (the employer's free-text employment-type picklist:
"Full time", "Intern", …), `busunitname` (a department label), `createdate` ("11/9/2026",
M/D/YYYY), `applyurl` (present on most tenants; absent on the Applause listing row, whose apply
form is the on-site wizard). The description body exists only on the detail call.

Existing conventions this design follows (see `internal/ingest/sources/AGENTS.md`,
`internal/ingest/atsboard/AGENTS.md`): the `Job` struct and `HydratingSource` interface
(`internal/ingest/sources/kit/source.go`), the board-catalog `(provider, board)` model, and the
query-parameter recognizer mode.

## Goals / Non-Goals

**Goals:**
- Crawl any HireBridge-hosted career center (one board = one numeric company id) into the
  catalogue with full posting detail, following the existing hydrating-adapter shape (getro,
  livehire).
- Recognize HireBridge board/posting URLs for board-contribution intake without misfiring on
  the vendor's login page (with or without a cid), its API host, or a cid-less `details.aspx`.

**Non-Goals:**
- Discovering HireBridge tenants automatically (no public tenant directory; boards are added
  one at a time via `board_submissions`/`cmd/add-board`).
- Submitting applications through HireBridge (the apply form is a separate on-site wizard).
- Reading the nested `joblist`/`location` objects the listing rows carry — platform internals
  with no freehire `Job` counterpart.

## Decisions

**Adapter shape: `HydratingSource`, modelled on getro/livehire.** The listing carries identity
and facets but no body; the body exists only on the per-posting detail call. `FetchNew` lists,
then `fetchDetails` hydrates the unseen ids under the shared worker pool, marking seen postings
`SeenRefresh`. A `Fetch` list-only fallback is kept for callers that do not drive hydration.

**Board id = the numeric `cid` (digits, 1–10).** It is the only stable, human-assignable id:
it is the query parameter every page on the host carries AND the parameter every API call
takes. The recognizer uses `modeQuery` with a digits-only pattern — a parameter is a weaker
signal than a path segment, so a link without a `cid` (the exact bare `details.aspx` the
submissions queue received) names no board and is declined, per the queryBoards shape
requirement. The canonical collapses to `/v3/CareerCenter/v2/?cid=<board>`, so a posting and
its board listing map to one row.

**Listing is read whole; no pagination.** The API ignores the `startrow`/`endrow` window the
SPA sends and returns the full set every time (verified: the full 4,339-row response regardless
of the window), so a page walk would either re-read the same rows or stop early. One request
per board is the whole listing.

**Closure: no self-closing signal.** Neither the listing nor the detail carries a closed or
disabled flag the open catalogue respects (the row-level `disable` field lives in the nested
`joblist` object and is not the posting's lifecycle state). A posting that leaves the listing
closes through the unseen-job sweep like any non-self-closing source; the adapter implements
neither `selfClosing` nor `UnseenSweepExemptProviders`.

**Employment type: unit-word map over the free-text picklist, unknown → unset.** `jobtypename`
is the employer's own text ("Full time", "Intern"). Only whole unit words are matched onto
`vocab.EmploymentTypeValues`; anything else leaves the field empty for the pipeline's
dictionaries. A compile-time guard pins the mapped values inside the vocabulary.

**Dates through `parseLayout("1/2/2006", …)`.** `createdate` is M/D/YYYY; the kit's
`NotFuture` guard catches the mangled parses.

**Apply URL only when the listing states one.** `applyurl` (a platform `AppLink.aspx` address)
maps to `ApplyExternal` + `ExternalApplyURL`; a row without one stays `ApplyOnSite`. No extra
request is spent on apply forms.

## Risks / Trade-offs

- The WAF sits on the recruit host, not the API host. If HireBridge ever moves the API behind
  the challenge, crawls fail visibly (board health) and the scrapling tier is the established
  escalation path — out of scope for this adapter.
- The double-encoded JSON is an ASP.NET layer's habit; if a future deployment returns a plain
  array, the envelope's decoder accepts both shapes (it falls back to the raw bytes when the
  body is not a JSON string).
- A cid is opaque digits, so `Company` shows the employer name the listing itself states on
  every row (`companyname`), not the id — no `PlaceholderLabel` path needed.

## Migration Plan

Additive only: a new adapter, one registry line, one recognizer row plus its `queryBoards`
entry. No schema changes, no backfill. The submitted posting's board (cid=7866, Applause) can
be added with `cmd/add-board` after merge.

## Open Questions

- Whether other HireBridge tenants exist at meaningful scale (the platform is small and
  US/enterprise-leaning; submissions will tell).
- Whether any tenant serves a salary in the structured `externalpaylow`/`externalpayhigh`
  fields the nested `joblist` object carries — none was visible in the observed listings, so
  the adapter reads no salary rather than guessing.
