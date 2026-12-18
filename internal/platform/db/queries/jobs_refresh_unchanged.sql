-- name: RefreshUnchangedJob :one
-- The cheap half of the ingest write path, tried before UpsertJob: a crawl that re-sees a
-- posting identical to the stored row refreshes its liveness and writes NOTHING else. Matching
-- nothing (pgx.ErrNoRows) is the signal to run the full upsert — which is also what a brand-new
-- posting gets, since it too matches no row, and both want the same statement.
--
-- Why this exists: UpsertJob's DO UPDATE carries no WHERE, so a re-ingest rewrites the whole
-- tuple — re-TOASTing a ~2.5KB description and touching every index on the table — to move a
-- timestamp.
--
-- The ONLY write is to job_activity (last_seen_at and hydrated_at); the jobs tuple is read,
-- never written and never locked, which is what the split is for. The match key is read from jobs
-- in `hit`; the target of the UPDATE is the activity row, so a writer that changed the row while
-- this statement waited for the activity lock is detected by state_version (see FENCE below).
--
-- updated_at is deliberately NOT stamped, so the column comes to mean "content last changed"
-- rather than "last crawled". Two live readers see that: the jobs sitemap serves it as <lastmod>
-- (ListJobSitemapFreshest -> internal/api/handler/sitemap.go), where a timestamp that stopped
-- claiming every posting changed on every crawl is the honest signal rather than the one search
-- engines learn to discount; and jobview puts it on the public wire. It also makes
-- ListJobsUpdatedAfter viable for the first time — that query is currently dormant (no caller,
-- and cmd/reindex has no --since flag despite what its comment says), because a column stamped
-- on every crawl selects the whole catalogue and answers nothing.
--
-- The match key is (content_hash, cities, salary_*_source, english_level, is_tech), not the
-- hash alone. Those are what the upsert writes that jobhash.Of does not read — a caller's
-- structured city list overrides the location-derived one, a structured salary
-- (Lever/Ashby/Recruitee) is a base fact rather than something Of hashes, english_level gained
-- a structured tier of its own (profession.hu states it as a picklist) so it too can move while
-- every hashed field stands still, and is_tech can now move the same way: a source's structured
-- IsTechHint (Profession's dedicated itdev/itops boards, issue #2601) can flip it from unknown
-- to true while title/category/every hashed field stay put. Folding them into the hash instead
-- would change every stored content_hash at once and make the first crawl after deploy rewrite
-- and re-index the whole catalogue — 6.6M rows through a queue that drains at ~9 documents a
-- second. engagement is in the key for the same reason as english_level: a Brazilian board's
-- CLT/PJ picklist (sources.Job.Engagement) can move it while every hashed field stands still,
-- and a dictionary extension moves it for the postings whose text gains a term — both reach
-- the full upsert, and its search enqueue, on the next crawl. Note the asymmetry with education_level, which IS hashed: it was hashed before either
-- had a structured tier, and moving it out now would cost exactly the storm this key exists to
-- avoid. IS NOT DISTINCT FROM (not =) on the nullable salary bounds and on is_tech so a NULL
-- (unset/unknown) still matches its own kind — a plain = would push every sourceless/unknown job
-- off the cheap path forever. Whether the key still covers every written column is enforced by
-- TestUpsertParams_CheapWriteMatchKeyCoversEveryColumnItWrites (internal/job); add a derived
-- column outside the hash and it fails there. metros is covered the way countries and regions
-- are: Derive reads it off the location, which the hash covers, or off a caller's structured
-- cities (in the key) and countries.
--
-- A NULL stored content_hash (a legacy row predating the column) compares unequal and so takes
-- the full path, which is right: nothing is known about what it holds.
--
-- closed_at IS NULL is correctness, not economy. A closed posting that reappears with identical
-- content must reach UpsertJob, which is what clears closed_at and resets the strike count.
-- Refreshing its liveness here would leave it closed while the unseen sweep kept seeing it.
--
-- RETURNING is four narrow columns, NOT sqlc.embed(jobs), and that is the point rather than an
-- economy: embedding the row would detoast the ~2.5KB description and ship semantic_embedding
-- back for every re-seen posting, adding read amplification to the path built to remove write
-- amplification. These four are everything the caller reads on this branch — the id for the
-- enrichment enqueue and the apply-form capture queue, source and company_slug for the
-- crawled-set that scopes the post-run sweep, and duplicate_of for the index-push gate. The
-- fuller row is only ever needed to BUILD a search document, which by construction this branch
-- never does. TouchJob, the hydrating-source sibling, returns company_slug alone for the same
-- reason.
-- hydrated_at IS stamped, unlike updated_at, and the two say different things on purpose:
-- updated_at means "content last changed", hydrated_at means "last written from a body we had
-- just fetched". Reaching this statement at all means the crawl carried a body — an adapter
-- that cannot fetch a posting's detail drops the posting rather than writing a body-less row
-- (echojobs.FetchNew, workday.detail) — and that the body was identical to the stored one,
-- which is precisely the case a staleness check over updated_at would misread as never-read.
--
-- FENCE. A refresh that waits for the activity row (a closer, a content write, a metadata
-- rekey holds it) is re-evaluated on the LATEST version of that row but against the SNAPSHOT of
-- jobs, so a predicate on jobs cannot notice the change. job_activity.state_version is bumped by
-- the state trigger (migration 0258) on every write to a column this match key reads, so
-- comparing it with the version read in the same snapshot catches exactly that. A snapshot hit
-- the fence rejected comes back with fenced = true and writes and enqueues nothing; no row at
-- all means nothing matched (pgx.ErrNoRows, the signal for the full upsert). A fenced statement
-- has ALREADY locked the activity row and keeps the lock to the end of its transaction, so the
-- caller must roll back and retry from a fresh transaction; falling through to UpsertJob in the
-- same one takes the jobs tuple after the activity row, the reverse of the global lock order.
--
-- One thing IS queued: a canonical posting re-seen after search had withheld it for going
-- unseen (search.Withheld). Its content is unchanged, but its document was removed, so the
-- drain must bring it back; prev carries the last_seen_at the update replaces. The cutoff is
-- search.UnseenWindow, the shortest window — a source with a longer one gets a harmless
-- extra push.
WITH hit AS MATERIALIZED (
    SELECT j.id, j.source, j.company_slug, j.duplicate_of, j.is_private,
           COALESCE(j.posted_at, j.created_at) AS eff_posted_at,
           a.last_seen_at AS prev_seen_at, a.state_version AS ver
    FROM jobs j
    JOIN job_activity a ON a.job_id = j.id
    WHERE j.source = sqlc.arg(source)
      AND j.external_id = sqlc.arg(external_id)
      AND j.content_hash = sqlc.arg(content_hash)
      AND j.cities = COALESCE(sqlc.arg(cities)::text[], '{}')
      AND j.salary_min_source IS NOT DISTINCT FROM sqlc.arg(salary_min_source)
      AND j.salary_max_source IS NOT DISTINCT FROM sqlc.arg(salary_max_source)
      AND j.salary_currency_source = sqlc.arg(salary_currency_source)
      AND j.salary_period_source = sqlc.arg(salary_period_source)
      AND j.english_level = sqlc.arg(english_level)
      AND j.is_tech IS NOT DISTINCT FROM sqlc.arg(is_tech)
      AND j.engagement = COALESCE(sqlc.arg(engagement)::text[], '{}')
      AND j.team = sqlc.arg(team)
      AND j.application_deadline IS NOT DISTINCT FROM COALESCE(sqlc.narg(application_deadline)::date, j.application_deadline)
      AND (j.application_deadline IS NULL OR j.application_deadline >= (now() AT TIME ZONE 'UTC')::date)
      AND j.closed_at IS NULL
), refreshed AS (
    UPDATE job_activity a
    SET last_seen_at = GREATEST(now(), a.last_seen_at),
        -- Not when the "identical" body is the stored one the pipeline substituted for a failed
        -- fetch (job.Draft.BodyFromCatalogue): that body was not read.
        hydrated_at  = CASE WHEN sqlc.arg(body_from_catalogue)::boolean THEN a.hydrated_at
                            ELSE GREATEST(now(), a.hydrated_at) END
    FROM hit h
    WHERE a.job_id = h.id AND a.state_version = h.ver
    RETURNING h.id, h.source, h.company_slug, h.duplicate_of, h.is_private, h.prev_seen_at, h.eff_posted_at
), requeued AS (
    INSERT INTO search_outbox (job_id, job_posted_at)
    SELECT id, eff_posted_at FROM refreshed
    WHERE duplicate_of IS NULL AND NOT is_private
      AND prev_seen_at < sqlc.arg(withheld_if_seen_before)::timestamptz
    -- Re-stamped: a drain wave holding this entry may be removing the document right now.
    ON CONFLICT (job_id) DO UPDATE
        SET id = DEFAULT, created_at = now(), attempts = 0, last_error = '', failed_at = NULL
)
SELECT id, source, company_slug, duplicate_of, false::boolean AS fenced FROM refreshed
UNION ALL
SELECT id, source, company_slug, duplicate_of, true::boolean FROM hit
WHERE NOT EXISTS (SELECT 1 FROM refreshed);
