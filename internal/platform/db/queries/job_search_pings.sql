-- name: ListJobsToPing :many
-- The newest eligible postings of ONE tier this engine has not been told about yet, for
-- cmd/search-ping. The gate is what the search index admits (cmd/reindex's splitJobs):
-- open, canonical, public, and carrying a body (search.DescriptionMissing); an uncategorized
-- posting is indexed under "other" (#4412), so category does not gate. A URL worth
-- announcing is a URL the site itself claims, and the sitemap claims exactly what the
-- index holds. The body test is the raw column, not the stripped text the index tests;
-- a body that is only empty markup is the same small residual company_facets.sql names.
-- A talent network's posting ('talent-networks', collections.TalentNetworks) is indexed but
-- left out here, as the sitemap leaves it out: its page is noindex, and announcing it would
-- spend the daily budget on a URL the engine is told not to index.
--
-- `technical` picks the tier, and the two tiers partition the gate: true is the
-- is_tech postings, false is every other posting — the catalogue beyond IT, uncategorized
-- included. The split is not an eligibility rule, it is a PRIORITY one: an
-- engine with a scarce daily budget (Google, 200/day) asks for the technical tier
-- first and offers the rest only what that left, while an unbounded engine takes a
-- batch of each (see passes in internal/job/searchping). Two calls of one query rather
-- than an ORDER BY is_tech DESC, because that ordering cannot be served by the
-- created_at index and would sort every open posting to pick 200.
--
-- NEWEST FIRST is the whole selection policy within a tier, and it is doing two jobs.
-- The obvious one: a posting is most worth announcing while it is still open, and the
-- budget is far smaller than the catalogue, so anything but recency spends it on pages
-- whose moment has passed. The second is a quality guard we get for free — the sitemap
-- additionally excludes the "likely-evergreen" reality class, which lives only in the
-- search index and cannot be joined here, but that class is earned by a posting
-- staying open for a long time, so the newest rows have not had the chance to qualify.
-- Google adjusts the daily quota by the quality of what is submitted, which is why the
-- divergence is worth naming rather than leaving to be discovered.
--
-- The anti-join is served by job_search_pings_pkey; the ORDER BY by the same
-- open-and-recent index the public feed uses (jobs_open_created_idx), every other
-- predicate being a filter on that walk. `description <> ''` costs no de-TOAST: text
-- inequality compares the stored lengths first.
SELECT j.id, j.public_slug
FROM jobs j
WHERE j.closed_at IS NULL
  AND j.duplicate_of IS NULL
  AND NOT j.is_private
  AND j.public_slug IS NOT NULL
  AND j.description <> ''
  AND NOT ('talent-networks' = ANY (j.collections))
  AND (j.is_tech IS TRUE) = sqlc.arg(technical)::boolean
  AND NOT EXISTS (
      SELECT 1
      FROM job_search_pings p
      WHERE p.job_id = j.id
        AND p.engine = sqlc.arg(engine)
        AND p.kind = 'created'
  )
ORDER BY j.created_at DESC
LIMIT sqlc.arg(batch_size);

-- name: ListClosedJobsToPing :many
-- Postings that have CLOSED since they were announced, so the engine can re-read a page
-- whose validThrough has moved into the past.
--
-- A closure is a re-crawl, never a deletion: the page stays at HTTP 200 and keeps its
-- JobPosting markup with validThrough retired, which is one of the three ways Google
-- documents for taking a job posting down. Sending URL_DELETED for a page that is still
-- online is a misuse of the API, and the API's penalty is the quota.
--
-- Only postings this engine was ALREADY told about ('created'): announcing the closure
-- of a page an engine never heard of teaches it a dead URL and spends budget doing it.
-- That also keeps the candidate set naturally small — it can never exceed what has been
-- announced — which is why this needs no recency window of its own.
--
-- MOST RECENTLY CLOSED first, the mirror of the other query's policy: a stale listing is
-- most damaging while it is still ranking, and the oldest closures have long since been
-- re-crawled on Google's own schedule.
--
-- The plan is the point of the shape. Joining every 'created' ping to jobs reads a heap page
-- per announced posting (hundreds of thousands for IndexNow, and growing), and nearly all of
-- them are either still open or already pinged closed. So `pending` first narrows the ledger
-- without touching the jobs heap: the 'closed' anti-join is served by job_search_pings_pkey,
-- and "still open" is an index-only probe of the small open-rows index jobs_open_id_idx. Only
-- the survivors — postings that closed and were not yet re-announced — are read from jobs.
-- The open probe is a pre-filter, not the rule: the outer `closed_at IS NOT NULL` re-checks
-- the row it returns, so a stale visibility map or a row reopened in between costs a heap
-- read, never a wrong result. NOT is_private rides the outer filter, where the row is already
-- read, so the probe stays index-only.
WITH pending AS MATERIALIZED (
    SELECT created.job_id
    FROM job_search_pings created
    WHERE created.engine = sqlc.arg(engine)
      AND created.kind = 'created'
      AND NOT EXISTS (
          SELECT 1
          FROM job_search_pings closed
          WHERE closed.job_id = created.job_id
            AND closed.engine = sqlc.arg(engine)
            AND closed.kind = 'closed'
      )
      AND NOT EXISTS (
          SELECT 1
          FROM jobs open_job
          WHERE open_job.id = created.job_id
            AND open_job.closed_at IS NULL
      )
)
SELECT j.id, j.public_slug
FROM pending
JOIN jobs j ON j.id = pending.job_id
WHERE j.closed_at IS NOT NULL
  AND j.public_slug IS NOT NULL
  AND NOT j.is_private
ORDER BY j.closed_at DESC
LIMIT sqlc.arg(batch_size);

-- name: RecordJobSearchPing :exec
-- Record that this posting was announced to this engine, for this event. ON CONFLICT DO
-- NOTHING keeps a re-run after a partial failure from double-spending a budget that is
-- counted in hundreds per day: the row is what makes the send idempotent, so it is
-- written per URL as each send succeeds rather than once for the batch at the end.
INSERT INTO job_search_pings (job_id, engine, kind)
VALUES (sqlc.arg(job_id), sqlc.arg(engine), sqlc.arg(kind))
ON CONFLICT (job_id, engine, kind) DO NOTHING;

-- name: CountJobSearchPingsSince :one
-- How many URLs this engine has been sent since a moment, across BOTH events — what
-- bounds the day. The budget is the engine's, not the event's: a closure and a new
-- posting cost the same one call, so counting them separately would let the day's
-- allowance be spent twice.
--
-- Served by job_search_pings_engine_pinged_at_idx, which is why migration 0163 leaves
-- that index alone rather than re-keying it by kind: this query never filters on kind,
-- and an unconstrained column sitting between the two it does filter on costs a planner
-- without a B-tree skip scan every historical row for that engine.
SELECT count(*)
FROM job_search_pings
WHERE engine = sqlc.arg(engine)
  AND pinged_at >= sqlc.arg(since);

-- name: ListCompaniesToPing :many
-- The company pages this engine has not been told about, newest first.
--
-- job_count > 0 is the whole eligibility, and it is not a fresh judgement: it is the
-- same gate that puts a company in the sitemap, derived by cmd/recount-companies from
-- the postings the SEARCH INDEX will hold (see the long argument on the facet recount in
-- company_facets.sql). So a page announced here is exactly a page the site already claims,
-- and a company whose last posting drops out of search stops being offered without this
-- query knowing why.
--
-- NEWEST FIRST, matching the job query's policy: a company only just discovered is the
-- one no engine can have seen, and the older rows have had every chance to be crawled.
-- Not by job_count — the evidence points the other way. The company pages actually
-- ranking in Bing are the long tail (laserfocus, truebiz, read-bean, astra-tech-labs),
-- because for a small employer this page may be the only assembled list of its roles,
-- while a large one's own careers site already owns that query.
SELECT c.slug
FROM companies c
WHERE c.job_count > 0
  AND NOT EXISTS (
      SELECT 1
      FROM company_search_pings p
      WHERE p.company_slug = c.slug
        AND p.engine = sqlc.arg(engine)
  )
ORDER BY c.created_at DESC
LIMIT sqlc.arg(batch_size);

-- name: RecordCompanySearchPing :exec
-- Record that this company page was announced to this engine. Idempotent, for the same
-- reason its job sibling is: the row is what stops a re-run after a partial failure from
-- spending a bounded budget twice.
INSERT INTO company_search_pings (company_slug, engine)
VALUES (sqlc.arg(company_slug), sqlc.arg(engine))
ON CONFLICT (company_slug, engine) DO NOTHING;

-- name: CountCompanySearchPingsSince :one
-- How many company pages this engine has been sent since a moment. Counted separately
-- from the job ledger and then ADDED by the caller: the budget belongs to the engine,
-- and a company page costs it exactly what a job page does.
SELECT count(*)
FROM company_search_pings
WHERE engine = sqlc.arg(engine)
  AND pinged_at >= sqlc.arg(since);
