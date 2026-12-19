<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
  <img src="docs/assets/logo-light.svg" alt="freehire.me" width="84" height="84">
</picture>

# [**freehire.me**](https://freehire.me/?utm_source=github&utm_medium=readme&utm_campaign=hero)

<!-- The tagline is a deliberate subtitle under the title, so it skips a heading level. -->
<!-- rumdl-disable-next-line MD001 -->
### Every tech job, straight from the source — for you and your agent.

**Millions of live postings pulled directly from company career pages: no recruiters, no reposts, no dead links. Fully open source.**

[**Try it live →**](https://freehire.me/?utm_source=github&utm_medium=readme&utm_campaign=hero) · [Features](docs/features.md) · [Architecture](docs/architecture.md) · [Sources](#sources) · [API](#api) · [Add a source](#adding-a-source) · [Contributing](CONTRIBUTING.md)

[![Live](https://img.shields.io/badge/live-freehire.me-0a0a0a)](https://freehire.me/?utm_source=github&utm_medium=readme&utm_campaign=badge)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
![Go version](https://img.shields.io/github/go-mod/go-version/strelov1/freehire)
![Last commit](https://img.shields.io/github/last-commit/strelov1/freehire)
[![Stars](https://img.shields.io/github/stars/strelov1/freehire?style=social)](https://github.com/strelov1/freehire/stargazers)
[![Contributors](https://img.shields.io/github/contributors-anon/strelov1/freehire)](https://github.com/strelov1/freehire/graphs/contributors)

[![Chrome Web Store](https://img.shields.io/chrome-web-store/v/ijfaechijopdlikalojadpojmpilplnj?label=Chrome%20Web%20Store&logo=googlechrome&logoColor=white&color=4285F4)](https://chromewebstore.google.com/detail/freehire/ijfaechijopdlikalojadpojmpilplnj)
[![Firefox Add-ons](https://img.shields.io/badge/Firefox%20Add--ons-install-FF7139?logo=firefoxbrowser&logoColor=white)](https://addons.mozilla.org/firefox/addon/freehire/)
[![App Store](https://img.shields.io/badge/App%20Store-download-0D96F6?logo=appstore&logoColor=white)](https://apps.apple.com/app/freehire-open-job-search/id6801885119)

<br>

<!-- Product Hunt: launching 26 August 2026. The badge is Product Hunt's own embed,
     one SVG per theme, picked by prefers-color-scheme the same way the logo above is.
     Its own utm_campaign so this traffic is separable from the site footer's badge. -->
<a href="https://www.producthunt.com/products/freehire?embed=true&amp;utm_source=badge-featured&amp;utm_medium=badge&amp;utm_campaign=badge-readme">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.producthunt.com/widgets/embed-image/v1/featured.svg?post_id=1196233&amp;theme=dark">
    <img src="https://api.producthunt.com/widgets/embed-image/v1/featured.svg?post_id=1196233&amp;theme=light" alt="freehire — every IT job, straight from the source | Product Hunt" width="250" height="54">
  </picture>
</a>
<a href="https://trendshift.io/repositories/55060?utm_source=repository-badge&amp;utm_medium=badge&amp;utm_campaign=badge-repository-55060" target="_blank" rel="noopener noreferrer"><img src="https://trendshift.io/api/badge/repositories/55060" alt="strelov1%2Ffreehire | Trendshift" width="250" height="55"/></a>

<!-- Datacircle's ranking and our sponsor, side by side. Byteful's link is their own,
     UTM tags included, as they asked for it. -->
<a href="https://datacircle.dev/best-full-job-posting-api"><img src="docs/assets/readme-datacircle.svg" alt="Freehire ranked #1 in Datacircle's ranking of the best full job posting APIs, November 2026" width="250" height="54"></a>
<a href="https://byteful.com/?utm_source=github&amp;utm_medium=github-sponsor&amp;utm_campaign=freehire_github_sponsorship"><img src="docs/assets/readme-byteful.svg" alt="Sponsored by Byteful: ethical proxies. Code FREEHIRE10 for 10% off residential proxies" width="250" height="54"></a>

<br>

<a href="https://www.linkedin.com/in/istrelov/"><img src="docs/assets/readme-linkedin.svg" alt="Follow Ilya Strelov on LinkedIn" width="250" height="54"></a>
<a href="https://x.com/strelov1"><img src="docs/assets/readme-x.svg" alt="Follow @strelov1 on X" width="250" height="54"></a>
<a href="https://discord.gg/79cgB9RRfx"><img src="docs/assets/readme-discord.svg" alt="Join the Freehire Discord community" width="250" height="54"></a>

<br>

<img src="docs/assets/freehire.gif" alt="freehire: faceted search narrowing millions of live postings by region, work format, specialization and seniority, each linking straight to the company's own careers page" width="860">

</div>

## Why freehire?

- **Straight from the source.** Every listing is crawled directly from a company's
  own ATS — Workday, Greenhouse, Lever, Ashby, iCIMS and a long tail of others — and
  links to the original posting. No recruiter reposts, no aggregator middlemen, no
  dead links.
- **One schema, deduplicated.** The same role posted to three boards collapses into
  one entry: every posting is normalized into a single shape and deduplicated on a
  stable key.
- **Search that understands jobs.** Faceted full-text search over region, work mode,
  seniority, skills and salary — derived from curated dictionaries, never guessed.
- **Actually open.** MIT-licensed and self-hostable, pipeline and data both in the
  open. Adding a company is one row in the board catalog
  ([how](#adding-a-source)).
- **Yours to build on.** A clean HTTP API, a CLI, Telegram digests, and a whole
  workspace on top of the catalogue — see [Beyond the catalogue](#beyond-the-catalogue).
  Use the hosted site, run your own, or build on top.

Aggregating **millions of unique live postings** from **over a million companies**,
read from ATS platforms, a long tail of aggregators and direct feeds, and Telegram
channels. Reposts of one job across boards are collapsed. The live counts are on
[freehire.me/open](https://freehire.me/open?utm_source=github&utm_medium=readme&utm_campaign=stats),
and [Sources](#sources) breaks down a dated snapshot.

## Free and Pro

[freehire.me](https://freehire.me/?utm_source=github&utm_medium=readme&utm_campaign=plans) is free for finding and tracking a job,
for good: every posting and every filter, AI search, alerts by email, Telegram and
push, the application board, the inbox that sorts employer replies, and search from
ChatGPT, Claude or any agent over MCP.

**Pro ($9/month)** adds the AI that does the applying with you:

- **CV tailoring for each vacancy**, with a cover letter — it invents nothing
- **The AI assistant**, unlimited
- **The browser extension's AI agent fills application forms** for you
- **Auto-apply in the background**, within a daily limit

Cancel any time; not what you expected — email within 14 days for a refund.
**[See plans →](https://freehire.me/pricing?utm_source=github&utm_medium=readme&utm_campaign=plans)**

> If freehire saves you time — or you just like the idea of jobs straight from the
> source — a ⭐ helps other people find it.

## Beyond the catalogue

Finding the posting is half the problem. The other half — writing the CV,
sending it, and knowing what happened to it — is built on the same data, in the
same repository, under the same licence.

| | |
| --- | --- |
| **Find** | Faceted search, curated collections, saved searches with email/Telegram digests, shared boards, market analytics, the ghost-job signal |
| **Apply** | CV builder with ATS-safe PDF templates, deterministic CV↔vacancy scoring, AI fit analysis, CV tailoring that invents nothing, tracer links, referrals |
| **Track** | An application board with stages, a mail inbox that links recruiter replies to the application they answer, an append-only event ledger, reminders |
| **Ask** | An in-process agent with five presets — chat, browse, profile, CV tailoring, interview rehearsal — with no shell and no minted credential |
| **Build on** | A public API that needs no key for personal use, a [CLI](https://github.com/strelov1/freehire-cli), a hosted MCP server at `https://freehire.me/api/v1/mcp` (OAuth sign-in, [setup](https://freehire.me/mcp)) and a [local one](https://github.com/strelov1/freehire-mcp) (`npx -y freehire-mcp`), a form-filling browser extension, ChatGPT Actions |

**[Full feature reference → `docs/features.md`](docs/features.md)** — what each one
does, where it lives in the tree, and which need an LLM endpoint configured.

## Stack

- **Go** + [Fiber v2](https://gofiber.io/) — HTTP server
- **PostgreSQL** + [pgvector](https://github.com/pgvector/pgvector) — storage, filtering, semantic embeddings
- **[sqlc](https://sqlc.dev/)** — type-safe DB access from SQL (no ORM)
- **[Meilisearch](https://www.meilisearch.com/)** — full-text and faceted job search
- **[langchaingo](https://github.com/tmc/langchaingo)** — LLM access over any OpenAI-compatible endpoint (no vendor baked in)
- **[Bifrost](https://github.com/maximhq/bifrost)** — LLM gateway: per-user virtual keys, cross-provider fallback, spend tracking
- **[Langfuse](https://langfuse.com/)** — LLM call tracing and observability
- **[SvelteKit](https://kit.svelte.dev/) 2** (Svelte 5 runes) + **Tailwind 4** — the server-rendered frontend under `web/`
- **Redis** — rate limiting and realtime fan-out · **S3-compatible object storage** — CVs, headshots, previews
- **[Prometheus](https://prometheus.io/)** (via the node_exporter textfile collector) + **[Grafana](https://grafana.com/)** — metrics and dashboards for the ingest/LLM infrastructure
- **Docker Compose** — local development

## Quick start

```bash
make up        # build + start the whole stack in Docker:
               # api, web, postgres, meilisearch, redis, s3
curl localhost:8080/health
curl localhost:8080/api/v1/jobs
```

Migrations are applied automatically on first Postgres volume init
(the `migrations/` folder is mounted into `/docker-entrypoint-initdb.d`).
Changing a migration does not re-apply to an existing volume. `make migrate`
upgrades databases with recorded migration history. For older initdb volumes
without that history, follow the transition below before upgrading. Recreating
the volume with `docker compose down -v && make up` deletes its data.

If port 8080 is already taken, pick another host port:

```bash
HIRE_HOST_PORT=8090 make up
```

## Local development

```bash
mise run db:up           # shared Postgres, create and migrate this checkout
mise exec -- make run    # server on host, reads checkout DATABASE_URL
```

Copy `.env.example` to `.env` and adjust as needed. `JWT_SECRET` is required for
the server to start; OAuth and LLM credentials are optional (the features they
gate stay disabled when unset).

Compose uses the shared `hire` project: `make up` starts the full stack and
`make down` removes its containers for every checkout. For checkout-specific
work, use `mise run db:up`, then `mise exec -- make run`, `mise exec -- make psql`
or `mise exec -- make migrate`. These commands share the checkout environment
from `scripts/dev-env.sh`; migrations already recorded are skipped.

For an older Compose database without migration history, `make migrate` refuses
to run: the migration runner would otherwise mark every current file as applied,
including pending changes. First identify the Git commit whose migration files
were last applied to that database. With `DATABASE_URL` targeting that database,
baseline only that known set, then apply the current files:

```bash
applied_commit=<commit-whose-migrations-are-already-applied>
baseline_dir=$(mktemp -d)
git archive "$applied_commit" migrations | tar -x -C "$baseline_dir"
go run ./cmd/migrate -baseline -dir "$baseline_dir/migrations"
rm -rf "$baseline_dir"
make migrate
```

Do not guess the applied commit or baseline the current directory. If the
applied set is unknown, recover it from the database's setup records or recreate
a disposable development database after preserving any data you need.

## Commands

```bash
make help      # list all commands
make sqlc      # regenerate code from SQL (via Docker, no local sqlc needed)
make tidy      # go mod tidy
make psql      # local psql at DATABASE_URL
make reindex   # rebuild the Meilisearch index from Postgres
make migrate   # apply pending versioned migrations at DATABASE_URL
```

## Workers

The server only serves the API. Everything else — crawling, enrichment, indexing,
notifications — is a standalone, run-once worker meant for cron: it crawls or
drains its queue and exits. `ls cmd/` for the full list; the ones you are most
likely to run:

```bash
go run ./cmd/migrate       # apply pending migrations (run before deploying code that reads new schema)
go run ./cmd/ingest greenhouse  # crawl one provider's catalog boards and upsert jobs (also via INGEST_PROVIDER)
go run ./cmd/enrich        # drain the enrichment queue (LLM); needs LLM_* config
go run ./cmd/embed         # drain the semantic queue into pgvector chunks
go run ./cmd/search-drain  # push queued job writes into the live search index (run every 1-2 min)
go run ./cmd/reindex       # rebuild the Meilisearch index from Postgres (full swap)
go run ./cmd/tg-ingest     # crawl the active channels in telegram_channels
go run ./cmd/tg-extract    # LLM-extract vacancies from crawled Telegram posts
go run ./cmd/capture-apply-form  # fetch queued postings' ATS application forms
go run ./cmd/backfill-derive     # re-derive every deterministic column — facets, fingerprints,
                                 # slugs — in one keyset pass (follow with make reindex)
```

Every worker needs `DATABASE_URL` and exits non-zero on failure. No worker
hard-deletes jobs; the lifecycle only soft-closes them.

## Layout

```
cmd/                 entry points: server + the standalone workers above
migrations/          SQL schema (source for both sqlc and initdb)
web/                 the SvelteKit frontend
extension/           the Chrome side-panel extension
design-system/       shared tokens and components, linked into web/ and extension/
internal/            ~130 domain packages; the load-bearing ones:
  config/            env configuration
  database/ db/      pgxpool pool; generated sqlc code + queries/*.sql
  handler/           HTTP handlers
  auth/              auth primitives (JWT cookie, API keys) + OAuth sign-in
  sources/           source adapters (greenhouse / lever / adzuna / …) + registry
  boardcatalog/      the board catalog: which company crawls on which ATS, under what board id
  pipeline/          ingest runner (fetch → normalize → dedup → upsert)
  linksource/        resolves outbound job links found in Telegram posts
  telegram/          Telegram-channel crawl + LLM vacancy extraction
  enrich/            typed AI-enrichment contract + queue-draining runner
  search/ searchdrain/  Meilisearch indexing and query; incremental drain of the write queue
  embed/             semantic chunk embeddings into pgvector
  location/ classify/ skilltag/  the curated facet dictionaries — never guess, emit nothing
  ghost/             the posting-reality signal behind "is this job real?"
  jobview/           the single public wire shape of a job
  cv/ cvedit/        structured CVs + PDF rendering; cvedit is their only writer
  experience/        durable employments + evidence atoms behind every CV claim
  cvmatch/ matchanalysis/  deterministic CV↔vacancy score; the LLM fit analysis on top
  applyform/         captured ATS application forms, in the platform's own vocabulary
  userjob/ appevent/ per-user tracking (view / apply / save / stages) + the event ledger
  inbox/             recruiter mail → classify → link to an application
  assistant/         the in-process agent: turn loop, tools, transcripts
  browsertools/      relays tool frames between the agent and the browser extension
  referral/ collections/  employee referrals; curated company tags
  llm/ llmkey/       provider-agnostic LLM client + per-user spend attribution
```

## Architecture

How the pieces fit together — the crawl-to-search topology, what each directory
above is for, and walkthroughs of the three main flows (finding a job, tailoring a
CV, the in-app assistant), plus the auth model, notifications and the job
lifecycle: **[docs/architecture.md](docs/architecture.md)**.

It is the map; the per-package `AGENTS.md` files it links to are the territory.

## API

The catalogue is served over a public HTTP API. Search and filter it with
`GET https://freehire.me/api/v1/jobs/search`; `GET /api/v1/jobs` is a newest-first
list that ignores filters. Personal and non-commercial use needs no key. Showing or
storing the postings in a product you offer to others needs an
[API plan](https://freehire.me/jobs-api?utm_source=github&utm_medium=readme&utm_campaign=api)
and a key. All responses use `{"data": ...}` (single), `{"data": ..., "meta": {...}}`
(lists), or `{"error": msg}`; jobs and companies are addressed by their public slug.

```bash
curl "https://freehire.me/api/v1/jobs/search?work_mode=remote&category=backend&limit=5"
```

**For scripts and agents, the search part in one short Markdown file:
[freehire.me/docs/api.md](https://freehire.me/docs/api.md). Full reference, with every
endpoint, its parameters, auth mode and the whole search-filter vocabulary:
[freehire.me/docs/api](https://freehire.me/docs/api?utm_source=github&utm_medium=readme&utm_campaign=api).**

## Sources

Snapshot of 2026-12-03 — **8,296,795 unique open postings** across **1,026,809
companies**, from **486 registered source adapters**, 432 of them in the per-source snapshot;
**412** carry a posting today, 409 across the three kinds below and 3 manual-import
feeds. Counts are
unique open postings: a job reposted on several boards is counted once (the
per-kind sums below run slightly higher, since a posting two sources carry is
counted under each). Every source is one of three kinds:

- **ATS platforms** — one adapter per multi-tenant applicant-tracking system,
  each serving many companies (Workday, Greenhouse, Lever, iCIMS…).
  **176 platforms with postings · 5,672,182 open postings.**
- **Aggregators & job boards** — third-party feeds that republish many
  companies' postings (Adzuna, francetravail, himalayas, **97 Telegram channels**…).
  **173 with postings · 2,597,090 open postings.**
- **Company career sites** — direct single-company feeds crawled from a
  company's own careers page (Amazon, Apple, Google, Yandex, Sber…).
  **60 feeds with postings · 34,151 open postings.**

A source's kind is not configuration but a property of the adapter's own Go type,
so `internal/ingest/sources` classifies every provider without a network call.

Full per-source breakdown — every source with its own open-jobs count — lives on
its own page: [docs/sources.md](docs/sources.md), and always current at
[freehire.me/sources](https://freehire.me/sources?utm_source=github&utm_medium=readme&utm_campaign=sources).

## Adding a source

Adding a company is one row in the `boards` catalog — `company` + `provider` +
`board` — added through the "contribute a board" form on the site, or by a curator
with `go run ./cmd/add-board --provider=… --board=… --company=… --apply`. Adding an
ATS platform is a new adapter in `internal/ingest/sources` plus one line in
`sources.All` — every adapter speaks the same `Source` interface, and a board is
validated against the registry when it enters the catalog, before any crawl.

For most companies the platform is already supported, so adding them is just one
catalog row. Only when a company runs on an ATS we don't cover yet does it need a
new provider (a new adapter). Either way, if you want a source added,
**start by [opening an issue](https://github.com/strelov1/freehire/issues)** — name
the company and its careers URL, and we'll confirm whether it's a one-line add or a
new provider before any code.

## Frontend

A server-rendered SvelteKit 3 app (Svelte 5 runes, Tailwind 4, `adapter-node`)
lives under `web/` and consumes the API same-origin; a dev Vite proxy forwards
`/api` to the backend. Shared tokens and components come from the sibling
`design-system/` package — install it before building `web/` or `extension/`,
since it is symlinked, not copied. See [web/AGENTS.md](web/AGENTS.md).

## Browser extension

A Chrome extension puts the job-application agent in a side panel next to
whatever posting you're on: it reads the page when you ask it something, shows
a deterministic skill-coverage match against your freehire profile, and can
fill the application form for you. Source lives under `extension/`
([extension/AGENTS.md](extension/AGENTS.md)).

**[Install it from the Chrome Web Store →](https://chromewebstore.google.com/detail/freehire/ijfaechijopdlikalojadpojmpilplnj?hl=en-US&utm_source=ext_sidebar)**

## Contributing

**Contributions are welcome, and issues and PRs are open to everyone.** No
allowlist, no approval step — open one.

The easiest way to help is to **add a source**: submit a board through the
"contribute a board" form on the site, or send a new adapter in
`internal/ingest/sources`. Missing a company you would apply to? Contributing its
board takes a URL, and it is the single most useful thing you can send.

Questions and half-formed ideas are equally welcome in
[Discussions](https://github.com/strelov1/freehire/discussions) — no need to
polish them into an issue first. For anything large, an issue up front saves you
from building the wrong thing, but nothing stops you from just opening the PR.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the checks CI runs and
[AGENTS.md](AGENTS.md) for the architecture and conventions.

<a href="https://github.com/strelov1/freehire/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=strelov1/freehire" alt="Contributors" />
</a>

## Star History

<a href="https://star-history.com/#strelov1/freehire&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=strelov1/freehire&type=Date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=strelov1/freehire&type=Date" />
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=strelov1/freehire&type=Date" />
  </picture>
</a>

## Security

Found a vulnerability? Report it privately — see [SECURITY.md](SECURITY.md). Do
not open a public issue for security-sensitive reports.

## License

[MIT](LICENSE)
