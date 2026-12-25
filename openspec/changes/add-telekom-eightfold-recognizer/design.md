## Context

`eightfold` is a crawled source whose boards are `"<host>/<domain>"`:
`sources/eightfold.go` cuts the board on the slash, paths every request at `<host>` and
passes `<domain>` as the `?domain=` tenant key on both list generations and the detail
endpoint. The recognizer covers only vendor-hosted tenants
(`<tenant>.eightfold.ai/careers?domain=…`, `tenantHost` mode, eightfold.ai apex).

Deutsche Telekom runs its careers site on its own domain:
`https://careers.telekom.com/en/jobs/<slug>-<id>`. The page is server-rendered Next.js by
the careers host itself, but the platform beneath is Eightfold AI — the posting data carries
`job_source: "eightfold"`, the page renders `<span id="job-source">eightfold</span>`, and
apply buttons point at `https://growthhub.telekom.com/careers/apply?domain=telekom-growthhub.com&pid=…`.
The tenant's Eightfold career site lives on `growthhub.telekom.com`.

## Live verification (2026-12-03)

- `GET https://careers.telekom.com/en/jobs/machine-vision-trainee-m-f-d-563465375027473`
  (browser UA) → 200, `job_source: "eightfold"`, `similar_jobs` with sibling postings,
  `apply_url` on `growthhub.telekom.com` with `domain=telekom-growthhub.com`.
- Plain `curl` (no UA) → 403 on pages too: the careers host's edge proxy WAFs non-browser
  clients on EVERYTHING, but the pages come through with a browser UA. The `/api` paths
  (`/api/jobs-proxy/search`, `/api/pcsx/search`, with browser UA AND any combination of
  Referer / X-Requested-With / Accept / Sec-Fetch-* headers) answer 403 unconditionally —
  the edge never routes `/api` to the app.
- `GET https://growthhub.telekom.com/robots.txt` → 200, allows `/api/pcsx`, `/api/apply`,
  `/api/career_hub`, `/careers`.
- `GET https://growthhub.telekom.com/api/pcsx/search?domain=telekom-growthhub.com&query=engineer&page=1`
  → 200 with the tenant's positions (ten per page, `id`, `displayJobId`, `name`,
  `locations`, `postedTs`, …). Fetched twice, byte-identical size. Plain curl, no special
  headers — the API host has no edge WAF on `/api`.
- `GET …/api/pcsx/search?domain=telekom-growthhub.com&query=&start=10&num=10&sort_by=relevance`
  → 200, the adapter's exact pcsx page shape, second page of the listing.
- `GET …/api/pcsx/position_details?position_id=563465374522889&domain=telekom-growthhub.com&hl=en`
  → 200, full record (`jobDescription` HTML, `efcustomTextEmploymentType`, …).
- `GET https://growthhub.telekom.com/api/apply/v2/jobs/563465374522889?domain=telekom-growthhub.com`
  → 200, the legacy detail the adapter hydrates with: `job_description` 5.4 KB,
  `canonicalPositionUrl: https://telekom-growthhub.eightfold.ai/careers/job/563465374522889`.
- `GET https://telekom-growthhub.eightfold.ai/careers?domain=telekom-growthhub.com` → 200 (the listing URL the canonical collapses to).
- `GET …/api/pcsx/search?domain=growthhub.telekom.com` → 404: the domain key is the tenant
  domain, not the API host.

## Goals

- A `careers.telekom.com` posting link resolves to the Eightfold board the tenant is
  actually crawlable through, `telekom-growthhub.eightfold.ai/telekom-growthhub.com`.
- The canonical collapses to the tenant's listing, so every posting link maps to one board.
- Anything but a posting path on the careers host is declined: the host serves locale
  landing pages (`/en`, `/en/careers`), the listing (`/en/jobs`) and student-program pages
  that carry no posting id, and none of them proves the board beyond what the verified host
  mapping already does.

## Non-goals

- No generic recognition of vanity Eightfold hosts: unlike Firefish (whose board can be the
  vanity host itself, the RSS answering on the same host), an Eightfold vanity host does not
  name its tenant domain, and guessing it from the host would mint boards the API cannot
  resolve. Telekom is added as ONE verified row, like Arnold Clark before it.
- No adapter changes, no applyform work, no schema changes.

## Decisions

**Verified custom career host (`board_custom_hosts.go`), not a host-table row.** The
existing mechanism for "employer domain whose pages name a supported ATS" is exactly this
file (Ford → Oracle CX_1, Arnold Clark → Firefish). A `modeQuery` row on apex
`careers.telekom.com` would need `tenantHost`-style host-plus-parameter reading that the
query mode keys on a URL parameter — which a Telekom posting link does not carry. The row
maps the host to the board directly; the `?domain=` tenant key is configuration, not
something the link spells.

**The board's host is `telekom-growthhub.eightfold.ai`, NOT `careers.telekom.com`.** The adapter
paths every request at the board's host. The careers host 403s every `/api` path (verified
with the browser UA and the full Sec-Fetch header set — the edge blocks the path, not the
client), so a careers-host board would 403 its first crawl. Both the tenant's API host
`growthhub.telekom.com` and the vendor host `telekom-growthhub.eightfold.ai` answer the same
tenant (verified 2026-12-04: identical pcsx search results and position_details 200 on both).
The vendor host wins because it is the spelling the generic `<tenant>.eightfold.ai`
recognizer derives: the catalogue already held `telekom-growthhub.eightfold.ai/telekom-growthhub.com`
(a pending contribution from 2026-12-02), and an API-host board would have been a second board
for the same tenant — duplicate crawled postings and a second contribution reward.

**Gate: posting paths only (`telekomJobPath`).** The recognizer must not derive a board
from the listing or landing pages — not because they would resolve wrongly (the mapping is
host-constant), but because the contributions flow awards a reward per NEW board: a listing
link from a crawler or a second submitter must not re-mint the board after it is added; it
should reach the duplicate-check path as a non-board link or an exact duplicate instead.
`/en|de/jobs/<slug>-<numeric id>` with a 10+ digit id is the posting shape the site serves
(verified on the submitted link; the German spelling differs only in the locale segment).

**Risks.** If Telekom migrates careers sites again, the row silently declines (fail-safe:
unrecognized, not a false board). If the tenant domain changes, the board's first crawl
fails and the board is retired like any dead board.

## Decisions rejected

- `hostTable` row with `modeQuery`/`tenantHost`: needs a URL-carried parameter; Telekom
  links carry none.
- Mapping to `growthhub.telekom.com/telekom-growthhub.com` (the tenant's own API host): it
  answers, but it is a different board string from the vendor-host spelling the generic
  recognizer derives, so the same tenant would get two boards.
- Broadening the gate to any `/en/jobs` path (listing links included): mints duplicate-board
  rewards through the contributions flow.
