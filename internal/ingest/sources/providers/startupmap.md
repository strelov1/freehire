# StartupMap (`startupmap`)

**StartupMap traps** (`startupmap`; live-verified 2026-12-20 from a residential IP, plain
project User-Agent):

- `https://startupmap.one/api/jobs` (also `/api/jobs?b=mxv8e3dk`, the build-id cache-buster its
  own `/jobs` page preloads) is the authoritative live list: one ~12 MiB JSON array of 15,896
  roles on 2026-12-20. It is large enough that `GetJSON`'s tight body/timeout limits are the
  wrong tool; the adapter reads it with `GetStream`. Each row has `jobs_id`, title, location,
  country/remote/workplace_type and `apply_url`, but no employer name, description or canonical
  page slug.
- robots.txt disallows `/api` and `/api/jobs` is not linked from the page shell. The adapter
  uses the public empty-auth feed consciously, like `landingjobs` uses its disallowed `/api/v1/`
  endpoint: it is the only complete live listing (the same list the site's own browser loads).
- Detail hydration is two requests per unseen posting: `GET /api/jobs/<jobs_id>` returns
  `url_code`; then `GET /job/<url_code>` redirects to the canonical
  `/job/<slug>-<url_code>` page. That page inlines its payload in two
  `<script type="application/json">` blocks: `__job__` (title, `job_location`,
  `location_display`, `job_country`, `workplace_type`, `posted_at`,
  `text.description` Markdown, `text.facts.stack`, and a `closed` flag) and `__startup__`
  (employer `name`, `canonical` URL, `country`, `office_city`, `website_url`). The adapter
  reads those blocks and renders the Markdown body to sanitized HTML. Not every posting page
  emits a schema.org `JobPosting` `ld+json` block — posts with an empty description (for example
  `belfort_be-senior-software-engineer`, live 2026-12-20) do not — so a JSON-LD-only read drops
  valid postings. `closed: true` is skipped.
- Do not use `sitemap-jobs.xml`: on 2026-12-20 it had 13,599 URLs, about 2,300 short of the live
  API catalogue, while retaining old entries (as far back as 2016) that no longer appear in
  `/api/jobs`; those stale pages still render a `JobPosting` with a freshly rewritten
  `validThrough`, so they look alive even though the employer closed them. The sitemap is
  newest-first by `lastmod`, but its incompleteness makes API listing the source of truth.
- **Geography:** `Countries` comes only from the posting's `job.job_country`; the employer-level
  `startup.country` is `FallbackCountries`, so the geography resolver uses it only when the
  posting itself states no country. Location prefers the page's job location fields, then the
  listing row's `location_display`, and only then the employer office city.
- **`fullCatalog`.** Every run reads the whole `/api/jobs` document or fails (a listing error or
  empty list fails the crawl). A listed posting left for the detail budget, deadline, or a failed
  detail keeps its `jobs_id` as a `DeferredDetail` marker, so the source-scoped sweep closes a
  posting whose employer has left the catalogue without closing live deferred postings.
- External id is the API `jobs_id`; the list and every seen-refresh use it directly. Seen rows
  carry identity fields only (`SeenRefresh`) and no URL, since the canonical page URL is only
  known after the detail's `url_code` lookup. The adapter paces requests to five a second
  (200 ms interval, burst 2), hydrates up to 600 unseen per run with 6 workers and a 5-minute
  deadline margin; a 404/410 detail drops the posting and a closed posting is skipped.
- StartupMap carries every startup function, not just engineering; the pipeline's dictionaries
  and enrichment decide relevance, not the adapter. It is a multi-company boardless aggregator;
  do not set `IsTechHint`.
