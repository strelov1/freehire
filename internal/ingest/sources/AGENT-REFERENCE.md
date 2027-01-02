# Source ingest conventions

## Scope

Source ingest: the provider registry and its adapters, entry validation, the per-board health sidecar, and related job-lifecycle mechanics. The board catalog itself is `internal/ingest/boardcatalog`.

## Provider notes

**Before you change, debug or add an adapter, read its note: `providers/<adapter>.md`**, named after the adapter's file (`profession.go` → [providers/profession.md](providers/profession.md)). A note holds that provider's traps: what was verified live, and why the adapter does what it does. A new provider's traps go in a new note, not in this file.

A few notes cover more than one adapter, and a note can name other adapters too, so ``grep -rl '`<adapter>`' providers/`` finds every note to read:

- [pandape](providers/pandape.md): `pandapelatam` · [hirist](providers/hirist.md): iimjobs · [justjoin](providers/justjoin.md): RocketJobs
- [dutch-public-boards](providers/dutch-public-boards.md): `werkenvoornederland`, `gemeentebanen`, `academictransfer`
- [taiwanese-hardware-makers](providers/taiwanese-hardware-makers.md): `mediatek`, `realtek`, `foxconn`, `asus`, `quanta`
- [work-mode-fields](providers/work-mode-fields.md): work-mode and country fields the listing hides, for `teamtailor`, `paylocity`, `workable`, `greenhouse`
- [linkedin](providers/linkedin.md): bounded public search, guest descriptions and confirmed closure

## Always true

- **The board catalog lives in Postgres, not in `sources/`** (#2357). `cmd/ingest <provider>` reads the `boards` table through `internal/ingest/boardcatalog`; a board is added with `cmd/add-board --provider=… --board=… --company=… --apply`, which reports by default and writes only under `--apply`. **The argument is a PROVIDER KEY, not a path** — pass a file path and the run reads no boards, logs `providers=0` and exits 0, which looks exactly like an empty catalogue.
- **The `sources/` directory is gone, and so is every board file.** `freehire-ops' provision/host2/gen-ingest-timers.sh` enumerates `SELECT provider FROM boards WHERE status IN ('pending','active')`, so a provider is SCHEDULED by the static timers because it has live boards; `cmd/ingest-scheduler` launches it only when its settings are also `enabled` and `managed` (`Settings.Schedulable`), and the timers keep running the unmanaged rest (see [ingestsched](../ingestsched/AGENTS.md)). Adding a provider is an adapter (`Source` interface), a line in `sources.All` (which maps each `provider` string to its adapter over a shared HTTP client), its boards via `cmd/add-board` — and a run of that generator on the host, which nothing deploys for you.
- **Run-once-and-exit worker** meant for cron (one schedule per provider, so providers crawl independently). **What decides that a provider is due lives in [internal/ingest/ingestsched](../ingestsched/AGENTS.md)** — the `ingest_schedule` / `ingest_run_state` tables and `cmd/ingest-scheduler` — not in a systemd unit file. The unit name is built from the same `boards.provider` string that selects the boards, so a provider cannot be scheduled under a name no adapter answers to (as `habr_career` once was, crawling nothing behind a timer named after a retired file).
- **A 429 holds back the whole HOST, not just the request that drew it** (`hostbackoff.go`). `Client.do` records every direct-egress 429 per host and makes every later request to that host wait — the server's `Retry-After` when it names longer, otherwise 1s, doubling to a 60s cap for each refusal that arrives after the previous hold expired (the 429s of one in-flight burst count once, or the first hold would jump straight to the cap), reset by the next 2xx. Honouring `Retry-After` per REQUEST was not enough under eight board workers: the other seven fired straight into the refusal, and once workable's budget tripped the rest of its fleet failed within minutes (see [providers/workable.md](providers/workable.md)). Held instead, the run slows to what the host admits and the boards it never reaches keep their last state. The hold also stops the client's own retries going out beneath a pacer (see [providers/workstream.md](providers/workstream.md)). The refusal fallback is a different IP and is not held. **A Cloudflare challenge is not a 429 here, whatever status it comes with**: a response marked `cf-mitigated: challenge` holds nothing, is not retried on the same egress (the refusal fallback still gets its one try), and its `*StatusError` carries `Challenge`, so the message reads `status 429 (Cloudflare challenge)` where a bare `status 429` passes for a rate limit. Workday's edge serves its challenge as a 429; read as a rate limit, every challenged request held its tenant's host for up to a minute and was retried into the same wall, and the Workday cycle stretched from 12 hours to weeks (December 2026, see [providers/workday.md](providers/workday.md)).
- **Adapters are read-only over public ATS JSON APIs.** Per-board crawl is independent: one failing board is counted (`stats.Failed`) but does not abort the rest.
- **Sources are keyless by default.** The exceptions are `usajobs` (`USAJOBS_API_KEY`), `reed` (`REED_API_KEY`), `careerjet` (`CAREERJET_API_KEY` + `CAREERJET_USER_IP` — see [providers/careerjet.md](providers/careerjet.md)), `wantapply` (`WANTAPPLY_API_KEY` — see [providers/wantapply.md](providers/wantapply.md)), `arc` (`ARC_SESSION_COOKIE` — see [providers/arc.md](providers/arc.md)), `francetravail` (`FRANCE_TRAVAIL_CLIENT_ID` + `FRANCE_TRAVAIL_CLIENT_SECRET`) and the WhatJobs markets (`WHATJOBS_PUBLISHER_IDS` — see [providers/whatjobs.md](providers/whatjobs.md)). The credential lives in the env, never in the catalog.
- **`All` is the crawl registry, `Taxonomy` is the classification one — the credential gates only the first.** `sources.All(client)` omits a keyed provider whose variable is unset, so its boards fail validation before any request goes out. `sources.Taxonomy()` (`All(nil)`, no transport, never Fetch through it) is **total**: what kind of source a provider is cannot depend on whether this host can crawl it. Everything that classifies rather than crawls — `FilterableProviders`, `ProviderKind` on the status page, `AggregatorProviders` in `cmd/reindex` and `cmd/ghost-crosscheck` — reads `Taxonomy`. Conflating the two silently reclassified `whatjobs` as an ATS on every keyless host, so none of its copies were suppressed.
- **A board is not always a tenant.** For `hh` it is a `professional_role`, for `trudvsem` an OKATO region code, for `whatjobs` and `careerjet` a SEARCH KEYWORD, for `edjoin` a JOB-TYPE id. Such a provider is an `aggregator` (many employers, company read per posting) but NOT `boardless` — the board is what selects the slice to crawl. A central searchable index does not by itself make a provider boardless: `edjoin` has exactly one, and the board still earns its keep, because what the slice buys is a catalogue the ingest filter cannot police on its own (see [providers/edjoin.md](providers/edjoin.md)).
- **Closing** — `sweepGrace`, `sliceBoardListing`, which failed page fails the board, `fullBoardListing`, `emptyBoardListing`, and a failed detail or board read versus a posting or board the platform says is gone — is in [AGENT-REFERENCE-CLOSING.md](AGENT-REFERENCE-CLOSING.md).
- **Dedup key is `jobs.UNIQUE (source, external_id)`.** `UpsertJob` is `ON CONFLICT` on it.
- **An Indian salary LABEL goes through one parser, `inrSalary` (`salary_inr.go`)** — use it in any adapter whose structured salary field is a display string ("₹12L – ₹18L", "12-18 Lacs P.A.", "INR 50,000 per month"), never on prose. A lakh or crore figure is annual CTC, as Indian usage fixes it; a plain rupee figure is read only beside a stated period, because "₹10,000 – ₹15,000" is a year's pay for nobody and a month's stipend for an intern, and a grouped figure beside a lakh one ("₹75,000 – ₹1.5L") does not borrow its unit. "Not Disclosed" and prose read as no salary.
- **`sources.UnseenSweepExemptProviders`** lists providers whose adapters implement the `selfClosing` marker — they emit `Job{Removed: true}` for taken-down postings and are excluded from the unseen-job sweep.
- **`board_health` holds ONLY runtime state** — the catalog itself is the `boards` table, and a row left behind for a board no longer crawled is inert. Retiring a board does not delete its health row, so `consecutive_failures` and `last_error` stay readable as the record of why it was retired.
- **An adapter MAY yield the platform's application form (`Job.ApplyForm`) or a company-level description (`CompanyDescriber`)** — both are ATS-family matters: their members are all platform-keyed ATS adapters, so the rules live with the family in [ats/AGENTS.md](ats/AGENTS.md#what-an-adapter-may-yield). The closing rules (`EmptyBoardListing`, the full-board close) stay here, in [AGENT-REFERENCE-CLOSING.md](AGENT-REFERENCE-CLOSING.md).


## How it works

**Board registry:** each adapter implements the `Source` interface and speaks a common normalized `Job` shape. `sources.All` is the registry map. Adapters are in `internal/ingest/sources/` and, as they move out by family, in its subpackages (`sources/ats`: `greenhouse.go`, `lever.go`, `ashby.go`, …) — one `.go` file per provider with matching `_test.go` files. `config.go` holds `Config.Validate` (the registry check) and `BoardDedupeKey` (the identity two catalog rows are one crawl target under).

**Ingest pipeline:** `cmd/ingest` loads the provider's live boards from the catalog, then delegates to the `pipeline.Runner` which fetches each board once, normalizes postings, and `UpsertJob`s them (idempotent on the dedup key). New postings are enqueued into `enrichment_outbox` in the same transaction (transactional-outbox).

**Per-board health:** `board_health (provider, board, region)` tracks `consecutive_failures`, `cooldown_until`, `last_error`, timestamps, `last_ingested_count`. `region` (`text NOT NULL DEFAULT ''`, migration `0077`) disambiguates a board id that repeats across independent regional slices — Adzuna's `it-jobs` exists once per country — so each slice gets its own health row; every region-less provider passes `''`, matching the column's default. The `pipeline.Runner` uses an optional `BoardHealth` port (nil = feature off). It **skips a board whose `cooldown_until` is in the future** (counted `Cooled`, not `Failed`). Backoff (`pipeline.CooldownFor`): no cooldown below **3** consecutive failures, then `6h·2^(f-3)` capped at **24h**. A success self-heals. The backoff is Go-owned and unit-tested.

**Incremental search indexing:** `cmd/ingest` queues each crawl's **new or content-changed** open jobs into `search_outbox` (`job_id` only, `ON CONFLICT DO NOTHING`), atomically in the same transaction as the upsert — the worker never talks to Meilisearch. The change signal is `jobs.content_hash` returned by `UpsertJob` as `inserted`/`changed`. The enqueue is unconditional on `MEILI_MASTER_KEY` — an unconfigured deployment simply never drains the queue. Draining is `cmd/search-drain`'s job, on its own schedule (see [internal/search/searchdrain/AGENTS.md](../../search/searchdrain/AGENTS.md)). Full reindex (`cmd/reindex`) stays the source of truth — it owns settings, compaction, and removing closed-job documents.

**Proxy egress (opt-in, IP-blocklisted providers):** some ATS edges IP-blocklist the prod datacenter IP (e.g. eightfold 403s every prod-IP request while a residential IP is served). `SOURCES_PROXY_URL` (form `http://user:pass@host:port`) routes only the providers in the `proxiedProviders` allowlist through that egress proxy; everything else stays on the direct IP. Unset = no-op; set-but-invalid fails the run at startup. `cmd/ingest` calls `sources.ApplyProxyEgress(registry)` after `All`. The proxy endpoint + credentials live entirely in env — nothing is hardcoded. **SSRF caveat:** on the proxied path the guarded dialer vets the *proxy's* IP, not the ultimate target (the proxy resolves that), so `proxiedProviders` must list only trusted, fixed-host providers — never the link-following/liveness paths, which keep the direct target-guarded client.

**Link-following (`internal/ingest/linksource/`):** resolves a single outbound job-detail URL into a vacancy under the destination's own identity. A `LinkSource` adapts a single detail page (unlike `sources` which adapts a whole ATS board). Matching by link host. The resolved job dedups against the same posting if another source also has it.

**Job lifecycle — soft-close via `closed_at`:**

1. **Ingest sweep** (`CloseUnseenJobs`): post-run sweep closes a provider's jobs unseen for 48h. A reappearing posting reopens via the upsert. Self-closing sources are excluded.
2. **Stream-driven self-close** (`CloseJobBySourceExternalID`): self-closing sources emit `Job{Removed: true}`; the pipeline routes this to the Store's optional `closer`.
3. **Liveness probe** (`cmd/liveness`): URL-probes orphan jobs from non-board sources. Closes after two consecutive `expired` reads (the `liveness_strikes` counter).

**Telegram ingest** is a two-stage queue (crawl then LLM-extract): `cmd/tg-ingest` crawls the active `telegram_channels` rows into `telegram_posts`; `cmd/tg-extract` drains via the LLM. Both are run-once-and-exit cron workers.

## Recent-only crawls (`RecentSource`)

An adapter whose platform documents a publication-date filter implements `RecentSource.FetchRecent(ctx, e, window)`, which `cmd/ingest` calls instead of `Fetch` when the run sets `INGEST_RECENT_DAYS`. It returns only postings published inside the window and never signals a removal; the pipeline treats the result as no evidence of what is gone (no sweep, no board-health writes). An adapter without it is skipped and counted (`recent_unsupported`), never crawled in full. Adzuna is the only adopter: it sends the window as `max_days_old`.

Adding another adapter takes its own change, citing the source's documented date parameter and checking it against the live API by hand: fixtures prove only the request shape. Do not adopt it by sorting newest-first and stopping early, which is a guess about the source's ordering rather than a filter.

## Limitations

- The ingest sweep has a trade-off: a missed run can leave an orphan open until a future reconcile; the change window is sized wide enough to absorb a skipped cron.
- Self-closing sources: a missed `removed` event from the feed can leave a vacancy open until the next reindex.

## A crawl that reads nothing of what it listed must fail

`echojobs` published `ingested=0 failed=0`, exit 0, green unit, every four hours for 19 days
while its pages sat behind a bot wall (freehire#2588). A dropped posting never reaches the
pipeline — `Stats` counts `saveOne` failures, not candidates an adapter discarded — so from
every side but the adapter's, a total outage and a source with nothing to offer are the same
result.

So a hydrating adapter that listed candidates and read **none** of them returns an error.
There is deliberately no threshold: "some candidates, none read" is the whole signal, and how
many consecutive failures matter is `board_health`'s question. No candidates at all still
succeeds — a quiet source is not a broken one.

A bounded, per-page aggregator (a per-run budget, a deadline margin, the coverage gate judged on
the listing) writes that walk once: `hydrateNew` (`kit.HydrateNew`) partitions the listing into
seen refreshes, covered body-less postings and the pages the budget buys, reads them through
`FetchDetails`, fails on none-answered and logs the deferrals. An adapter supplies its `Hydration`
(log names, budget, workers, margin), its base-job builder, and — only when the budget should not
go to the head of the listing — an `order` for the unseen slice. `Backlog` spends a part of the
budget on the moving window of `hydrationLanes`. A page that failed is dropped until a later run
reads it, unless the adapter asks for a marker in its place: `MarkUnreadable`, or `DeferIdentities`
when the listing names the posting by its stored identity. The adapters it does not fit keep their
own loop: one that fills its fresh lane from a search (`jobsch`), stores a posting without its body
when the page failed (`skipthedrive`), stops at a rate limit (`pracuj`), or has no none-answered
failure (`vagas`, `devglobaljobs`, `xing`).

## The Scrapling tier (the sources no plain client reaches)

`scraplingProviders` (scraplingtier.go) sends a provider's requests through
[services/scrapling-fetch](../../../services/scrapling-fetch/README.md) on the crawl host, over
[internal/platform/scraplingfetch](../../platform/scraplingfetch/AGENTS.md). Each row names a
mode — `http` (one request with Chrome's TLS fingerprint, ~0.2-2 s) or `browser` (a stealth
Chromium navigation that solves Cloudflare challenges, ~5-9 s once the first page on a host has
paid ~110 s for the challenge) — and whether it egresses through the proxy the service holds.
`http` mode sends no `Referer` unless the row names one (`withReferer`, as `hellowork` needs).
Every row is the cheapest route the 2026-10-20 spike measured to pass;
[the design](../../../docs/superpowers/specs/2026-10-20-scrapling-fetch-design.md) has the
per-source, per-mode table, including the sources that spike did NOT rescue (echojobs, neogov,
dodo).

Two of those were rescued on 2026-10-21, once the proxy came back from a Webshare outage that
had poisoned the spike's measurements: `neogov` (the crawl host's IP times out at TCP connect;
`http` + proxy reads the XHR listing and the detail pages) and `echojobs` (Vercel's checkpoint:
`http` + proxy drew a 429 about half the time, `browser` + proxy passed 10 of 10). echojobs used
to have a chromedp browser tier of its own (`browsertier.go`, freehire#2588); the checkpoint
began answering it with a 403 and it was deleted in favour of this row. Since 2026-10-25 the
checkpoint refuses the tier's browser too, and echojobs is dark. `nextExit` below reads it, but on
2027-01-02 every apply link was behind a paid membership, a posting stayed listed for 180 days
whether or not it was filled, and 34 of 45 sampled were open at the employer already, so the row was
left alone.

**`nextExit` is for a site that challenges addresses, not clients.** Since 2026-12-21 Cloudflare
gives the crawl host's own IP an interactive challenge on several sites, and no browser passes
it. Most of the rotating proxy's exits are challenged too, but some are served, so bayt, occ,
startupjobs and tenstreet go through `http` + proxy and ask for a refused page again, up to
`nextExitAsks` times. `nextExitSitemap` does the same for a sitemap: gulftalent and spainjobs are
refused there too. A paced site hands it the paced getter, so that every ask waits its turn, and
`nextExitWindow` keeps one page inside the time a run leaves free at its end. Measure the share of
asks that pass before adding a row (2026-12-24: 5 to 9 of 12 on the first four; 0 or 1 of 12 on
wuzzuf, indeed, jobbankdk, gradcracker, itviec and civilservicejobs, where it does not help.
2027-01-02: two in five on dsml, two in three to three in four on gulftalent, spainjobs and halyk).

**Walls move, so a row ages.** Ten sources went blind between November 2026 and January 2027 because
the address or the client their row used stopped being served, while another route of the same tier
was. When a source fails with a 403, a 429 or no answer, try its failing address on every route
before touching the adapter: plain from the crawl host, plain through the fixed and the rotating
proxy, and the fetcher with and without the proxy, several asks each. A wall can also answer 200:
skipthedrive shows some exits a waiting page, which read as an empty listing page until
`skipthedriveSite` made it a refusal. So check a new route with a crawl, not with one page, and after
a long outage open a few postings first: the site may have changed what it offers, as echojobs did.

It replaced the hosted Firecrawl tier, which carried bayt, gulftalent, wellfound, wantapply's
sitemap and hh's detail pages at a credit per page and ran out of credits in 2026-10.

**Measure what is behind the wall before adding a provider**: `bayt`'s IT category passed
**0 of 33** titles through `classify.IsTech` and `gulftalent`'s postings **5 of 400**
(2026-09-07). A browser page is not free — ~1-1.7 GB per live session on the crawl host.

**`ApplyScraplingEgress` must run LAST**, and `cmd/ingest` does. `gulftalent` is in
`proxiedFingerprintProviders` and `infojobs` in `proxiedProviders`, so both tiers write the same
registry entry — the override is *wanted* (those transports are measured as refused, this one as
served), so it is ordered instead of being a silent last-write-wins. Without `SCRAPLING_FETCH_URL` the override does not happen
and each keeps its earlier transport — which is also the rollback.

No adapter changed: the tier is a `*Client` whose transport forwards to the service, so every
getter, the retries and the body cap are the same code every other provider uses.
