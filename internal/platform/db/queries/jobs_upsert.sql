-- name: UpsertJob :one
-- Single atomic write: upsert the company (only when the slug is non-empty,
-- via the WHERE on the SELECT) and the job together, keeping the "one write =
-- one job" property of the pipeline's write path.
-- The enrichment columns are deliberately NOT written here: ingest carries no
-- enrichment, so a new row takes the table defaults ('{}' / NULL / 0) and a
-- re-ingest leaves any existing enrichment untouched. SetJobEnrichment (the
-- enrichment worker) is the sole writer of those columns.
-- countries/regions ARE written here: they are source facts parsed from the
-- location, not enrichment. COALESCE maps a nil arg to '{}', so a location that
-- yields no geography stores empty arrays (the columns are NOT NULL).
-- content_hash is the incremental-index change signal (internal/job/jobhash): the
-- `existing` CTE captures the row's pre-update hash (snapshot from before this
-- statement), so RETURNING can report whether the write inserted a new row
-- (`inserted`) or changed its searchable content (`changed`, true on insert and
-- for a legacy NULL hash). A re-ingest that only bumps last_seen_at reports both
-- false and needs no re-push to the search index. A reopen deliberately reads a NULL old
-- hash, so identical content still returns to search.
WITH existing AS (
    SELECT id, closed_at, closed_reason, application_deadline, is_private, team,
           CASE WHEN closed_at IS NULL THEN content_hash END AS old_hash, true AS existed
    FROM jobs
    WHERE source = sqlc.arg(source) AND external_id = sqlc.arg(external_id)
),
-- An employer extending the deadline reopens the posting. Remove an older expiry's
-- pending deletion so a delayed retry cannot delete the newly re-indexed document.
reopened_dequeued AS (
    DELETE FROM search_delete_outbox
    WHERE job_id IN (
        SELECT id FROM existing
        WHERE closed_at IS NOT NULL AND closed_reason = 'expired'
          AND sqlc.narg(application_deadline)::date >= (now() AT TIME ZONE 'UTC')::date
    )
),
expired_queued AS (
    INSERT INTO search_delete_outbox (job_id)
    SELECT id FROM existing
    WHERE closed_at IS NULL AND NOT is_private
      AND COALESCE(sqlc.narg(application_deadline)::date, application_deadline) < (now() AT TIME ZONE 'UTC')::date
    ON CONFLICT (job_id) DO NOTHING
),
company_upsert AS (
    INSERT INTO companies (slug, name)
    SELECT sqlc.arg(company_slug), sqlc.arg(company)
    WHERE sqlc.arg(company_slug) <> ''
    -- The NOT EXISTS keeps a crawl from touching its company row once per posting. It sits
    -- outside the ON CONFLICT because ON CONFLICT DO UPDATE locks the existing row even when
    -- its own WHERE rejects the update, and holds that lock until the posting's transaction
    -- commits (dedup lookups included). Guarded only there, every write of a big employer's
    -- postings queued on one company row: prod 2026-12-17, UpsertJob averaged 350-470 ms,
    -- mostly Lock:tuple waits on companies. So only a new company or a real rename reaches the
    -- upsert; the WHERE on the UPDATE stays for a rename to the same name that lands meanwhile.
    -- FOR KEY SHARE is what a foreign key would take: writers share it without waiting on each
    -- other or on a rename, but an orphan cleanup deleting the row (DeleteOrphanCompanies*) holds
    -- it off, and once that commits the row is gone, the guard passes and the insert recreates
    -- the company. A plain read would see the row in its snapshot and commit the posting
    -- without a company.
    --
    -- Unguarded, a board of 5,000 vacancies rewrote its company 5,000 times per pass (prod
    -- 2026-08-02: 286M updates against 305k rows, 32% dead tuples), and companies.updated_at,
    -- served as a hiring company's sitemap <lastmod>, claimed every company changed each crawl.
    --
    -- Only this copy is guarded. The same CTE in UpsertManualJob and UpdateManualJob fires once
    -- per moderator action, where the write costs nothing worth guarding.
      AND NOT EXISTS (
          SELECT 1 FROM companies c
          WHERE c.slug = sqlc.arg(company_slug) AND c.name IS NOT DISTINCT FROM sqlc.arg(company)
          FOR KEY SHARE
      )
    ON CONFLICT (slug) DO UPDATE SET
        name       = EXCLUDED.name,
        updated_at = now()
    WHERE companies.name IS DISTINCT FROM EXCLUDED.name
)
INSERT INTO jobs (
    source, external_id, url, title, company, company_slug, company_slug_folded, location, remote, description, posted_at,
    public_slug, countries, regions, cities, metros, work_mode, skills, seniority, category, is_tech, requires_clearance, via_recruiter, equity, clearance_levels, perks, engagement,
    posting_language, employment_type, education_level, english_level, experience_years_min, hours_per_week_min, hours_per_week_max,
    salary_min_source, salary_max_source, salary_currency_source, salary_period_source,
    content_hash, role_fingerprint, requirements_derived, application_deadline, closed_at, closed_reason, team, collections
) VALUES (
    sqlc.arg(source), sqlc.arg(external_id), sqlc.arg(url), sqlc.arg(title),
    sqlc.arg(company), sqlc.arg(company_slug), replace(sqlc.arg(company_slug), '-', ''), sqlc.arg(location), sqlc.arg(remote),
    sqlc.arg(description), sqlc.arg(posted_at),
    sqlc.arg(public_slug),
    COALESCE(sqlc.arg(countries)::text[], '{}'), COALESCE(sqlc.arg(regions)::text[], '{}'), COALESCE(sqlc.arg(cities)::text[], '{}'), COALESCE(sqlc.arg(metros)::text[], '{}'),
    sqlc.arg(work_mode), COALESCE(sqlc.arg(skills)::text[], '{}'), sqlc.arg(seniority), sqlc.arg(category), sqlc.arg(is_tech), sqlc.arg(requires_clearance), sqlc.arg(via_recruiter), sqlc.arg(equity), COALESCE(sqlc.arg(clearance_levels)::text[], '{}'), COALESCE(sqlc.arg(perks)::text[], '{}'), COALESCE(sqlc.arg(engagement)::text[], '{}'),
    sqlc.arg(posting_language), sqlc.arg(employment_type), sqlc.arg(education_level), sqlc.arg(english_level), sqlc.arg(experience_years_min), sqlc.arg(hours_per_week_min), sqlc.arg(hours_per_week_max),
    sqlc.arg(salary_min_source), sqlc.arg(salary_max_source), sqlc.arg(salary_currency_source), sqlc.arg(salary_period_source),
    sqlc.arg(content_hash), sqlc.arg(role_fingerprint),
    -- The requirements the posting states as a list under a recognized heading
    -- (internal/job/reqextract), derived from the same description the dictionary
    -- facets above are. COALESCE keeps the column NOT NULL when a posting yields
    -- none: an empty array and "never processed" are the same fact here.
    COALESCE(sqlc.arg(requirements_derived)::jsonb, '[]'::jsonb),
    -- The row's liveness and hydration live in job_activity, created by the insert trigger; the
    -- caller stamps them in the SAME transaction with ObserveJobActivity (job.Upsert).
    sqlc.narg(application_deadline)::date,
    CASE WHEN sqlc.narg(application_deadline)::date < (now() AT TIME ZONE 'UTC')::date THEN now() END,
    CASE WHEN sqlc.narg(application_deadline)::date < (now() AT TIME ZONE 'UTC')::date THEN 'expired' ELSE '' END,
    sqlc.arg(team),
    -- The company's curated-collection set, so search can filter a new posting by it at once. The
    -- conflict below leaves a stored set alone, also when the posting moves to another company:
    -- cmd/import-collections finds the ones that differ and tells search about each.
    COALESCE((SELECT c.collections FROM companies c WHERE c.slug = sqlc.arg(company_slug)), '{}')
)
-- public_slug is deliberately NOT in the DO UPDATE SET: the slug is minted once
-- at insert and is the row's stable public identity. Re-ingest of the same
-- (source, external_id) must not rewrite it, so external links stay valid even
-- if the slug builder changes later (that would be a deliberate migration).
ON CONFLICT (source, external_id) DO UPDATE SET
    url          = EXCLUDED.url,
    title        = EXCLUDED.title,
    company      = EXCLUDED.company,
    company_slug = EXCLUDED.company_slug,
    company_slug_folded = EXCLUDED.company_slug_folded,
    location     = EXCLUDED.location,
    remote       = EXCLUDED.remote,
    -- description comes from a separate, best-effort detail fetch (some adapters,
    -- e.g. habr_career, load it from a per-vacancy page that an anti-bot layer can
    -- intermittently fail). A failed fetch yields an empty description but still
    -- upserts the job, so writing EXCLUDED unconditionally would let a transient
    -- failure wipe a good description. Keep the stored value when the incoming one is
    -- empty; a non-empty description still overwrites, so real edits propagate.
    -- content_hash below stays the incoming fingerprint; the search drain rebuilds
    -- its document from the stored row, including the preserved description.
    description  = COALESCE(NULLIF(EXCLUDED.description, ''), jobs.description),
    posted_at    = EXCLUDED.posted_at,
    application_deadline = COALESCE(EXCLUDED.application_deadline, jobs.application_deadline),
    team         = EXCLUDED.team,
    -- An empty incoming description is a failed detail fetch, so the facets derived from
    -- the stored description keep their values; when the stored body is empty too, the
    -- title and location still refresh them. A real edit replaces them.
    countries    = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.countries ELSE jobs.countries END,
    regions      = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.regions ELSE jobs.regions END,
    cities       = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.cities ELSE jobs.cities END,
    metros       = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.metros ELSE jobs.metros END,
    work_mode    = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.work_mode ELSE jobs.work_mode END,
    skills       = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.skills ELSE jobs.skills END,
    seniority    = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.seniority ELSE jobs.seniority END,
    category     = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.category ELSE jobs.category END,
    is_tech      = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.is_tech ELSE jobs.is_tech END,
    -- Keep both readings in step with the preserved description after a failed fetch.
    requires_clearance = CASE
        WHEN EXCLUDED.description <> '' THEN EXCLUDED.requires_clearance
        ELSE jobs.requires_clearance
    END,
    clearance_levels = CASE
        WHEN EXCLUDED.description <> '' THEN EXCLUDED.clearance_levels
        ELSE jobs.clearance_levels
    END,
    -- Description-derived and never re-read elsewhere: a failed detail fetch (an empty
    -- incoming description, which leaves jobs.description as it was) must not drop the
    -- mark the stored description still earns — the requirements_derived guard below.
    via_recruiter = CASE
        WHEN EXCLUDED.description <> '' THEN EXCLUDED.via_recruiter
        ELSE jobs.via_recruiter
    END,
    -- The same guard: an empty incoming description is a failed detail fetch.
    equity = CASE
        WHEN EXCLUDED.description <> '' THEN EXCLUDED.equity
        ELSE jobs.equity
    END,
    -- perks is description-derived the same way: an empty incoming description derives
    -- none, and must not wipe the perks the kept description still states.
    perks = CASE
        WHEN EXCLUDED.description <> '' THEN EXCLUDED.perks
        ELSE jobs.perks
    END,
    -- engagement reads the title as well, but most postings state it in the body, so an
    -- empty incoming description keeps what the stored one was read as.
    engagement = CASE
        WHEN EXCLUDED.description <> '' THEN EXCLUDED.engagement
        ELSE jobs.engagement
    END,
    posting_language     = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.posting_language ELSE jobs.posting_language END,
    employment_type      = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.employment_type ELSE jobs.employment_type END,
    education_level      = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.education_level ELSE jobs.education_level END,
    english_level        = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.english_level ELSE jobs.english_level END,
    experience_years_min = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.experience_years_min ELSE jobs.experience_years_min END,
    -- Read from the title and the description; most postings state the week in the body, so
    -- an empty incoming description (a failed detail fetch) keeps what the stored one says.
    -- When the stored body is empty too, the title is all either was read from, so the
    -- incoming reading of it wins.
    hours_per_week_min = CASE
        WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.hours_per_week_min
        ELSE jobs.hours_per_week_min
    END,
    hours_per_week_max = CASE
        WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.hours_per_week_max
        ELSE jobs.hours_per_week_max
    END,
    salary_min_source      = EXCLUDED.salary_min_source,
    salary_max_source      = EXCLUDED.salary_max_source,
    salary_currency_source = EXCLUDED.salary_currency_source,
    salary_period_source   = EXCLUDED.salary_period_source,
    content_hash = EXCLUDED.content_hash,
    -- role_fingerprint is the repost-identity (internal/job/jobhash.RoleFingerprint):
    -- refreshed on re-ingest so a title/description edit re-clusters the role, but kept
    -- when the incoming description is empty and the stored body still stands.
    role_fingerprint = CASE WHEN EXCLUDED.description <> '' OR jobs.description = '' THEN EXCLUDED.role_fingerprint ELSE jobs.role_fingerprint END,
    -- Re-derived on every write, like the dictionary facets above, so an edited
    -- description refreshes the list — including to EMPTY, when the edit removed the
    -- posting's requirements section.
    --
    -- The guard keys on the incoming DESCRIPTION, not on the incoming derivation, and
    -- the difference is the whole point. What must not wipe a stored list is a failed
    -- detail fetch, which is exactly the empty-description case `description` guards
    -- against one branch up. Keying on the empty derivation instead would ALSO keep the
    -- list when a real edit deleted the section, and the page would then quote a
    -- posting that no longer says it — a false claim the reader cannot detect, arriving
    -- through the guard meant to prevent one.
    requirements_derived = CASE
        WHEN EXCLUDED.description <> '' THEN EXCLUDED.requirements_derived
        ELSE jobs.requirements_derived
    END,
    -- Reopening is the state trigger's business (migration 0258): it resets the strike count on a
    -- closed-to-open flip, so the two-strike grace survives a reopen. The crawl's observation
    -- (last_seen_at, hydrated_at) is job_activity's and is stamped by ObserveJobActivity.
    -- A posting removed for good (employer_deleted: a scam or a paid removal,
    -- internal/engage/jobremoval) stays closed whatever the source says: a re-listing must not
    -- bring it back.
    closed_at = CASE
        WHEN jobs.closed_reason = 'employer_deleted' THEN jobs.closed_at
        WHEN COALESCE(EXCLUDED.application_deadline, jobs.application_deadline) < (now() AT TIME ZONE 'UTC')::date
        THEN COALESCE(jobs.closed_at, now())
        ELSE NULL END,
    closed_reason = CASE
        WHEN jobs.closed_reason = 'employer_deleted' THEN jobs.closed_reason
        WHEN COALESCE(EXCLUDED.application_deadline, jobs.application_deadline) < (now() AT TIME ZONE 'UTC')::date
        THEN 'expired' ELSE '' END,
    updated_at   = now()
-- A substituted body was read before this statement took the row lock. If another write stored
-- a newer body in between, writing the facets of the older one over it would regress the row,
-- so the update is refused (no row returned) and the next crawl retries the posting.
WHERE NOT sqlc.arg(body_from_catalogue)::boolean OR jobs.description = EXCLUDED.description
-- Narrow on purpose, and never sqlc.embed(jobs): that expands to every jobs column, the
-- liveness stamps included, which the activity split moves to job_activity. A caller reads the
-- id, the identity the sweep scope and the index-push gate need, and whether the write left the
-- row closed; one that needs the whole row (linkimport builds a search document) re-reads it
-- through GetJob, which reads the jobs_read view.
-- reset_strikes: the row was closed before this write (PostgreSQL 18 RETURNING old). The old statement
-- cleared the strike count whenever it overwrote a closed row, including one an expired deadline
-- leaves closed; the state trigger covers only the closed-to-open flip, so the caller passes this to
-- ObserveJobActivity and the exception stays exact without another query.
RETURNING jobs.id, jobs.source, jobs.company_slug, jobs.duplicate_of, jobs.is_private, jobs.closed_at,
    (old.closed_at IS NOT NULL)::boolean AS reset_strikes,
    NOT COALESCE((SELECT existed FROM existing), false) AS inserted,
    -- The deadline rides the search document without changing the global content-hash
    -- format. Compare the resulting stored date: a missing incoming date preserves it.
    COALESCE(
        (SELECT old_hash FROM existing) IS DISTINCT FROM sqlc.arg(content_hash)
        OR (SELECT application_deadline FROM existing) IS DISTINCT FROM jobs.application_deadline
        -- team is not in the content hash either: an edited department must still reach the index.
        OR (SELECT team FROM existing) IS DISTINCT FROM jobs.team,
        false
    )::boolean AS changed;
