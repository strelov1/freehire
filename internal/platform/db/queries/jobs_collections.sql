-- name: ListJobsWithOutdatedCollections :many
-- The open postings whose copy of the company's curated-collection set (jobs.collections, taken when
-- the posting is inserted) no longer matches the company's own, for cmd/import-collections to hand to
-- CopyCompanyCollectionsToJobs.
--
-- One read of the whole table, for the analytics replica. It finds every difference, whatever left
-- it behind: a change of the company's set, a posting that moved to another company or reopened, a
-- run that died halfway. That costs less than looking up the postings of 25,000 tagged companies
-- one by one. Closed postings are left out, since search does not show them.
SELECT j.id
FROM jobs j
JOIN companies c ON c.slug = j.company_slug
WHERE j.closed_at IS NULL
  AND NOT j.is_private
  AND j.collections IS DISTINCT FROM c.collections
ORDER BY j.id;

-- name: CopyCompanyCollectionsToJobs :one
-- Give the listed postings their companies' collection sets, queue for search the ones it shows and
-- return how many changed. The rows are compared again under the lock, so one that closed or got the
-- set since it was listed is left alone.
--
-- The caller passes a bounded batch: one UPDATE over hundreds of thousands of rows deadlocked
-- against the live ingest writers on 2026-10-21. Postings are locked in id order and before their
-- queue entries. A live entry is re-stamped, as RequeueSearchOutbox does, because the wave that
-- claimed it may have read the old set.
--
-- updated_at stays: the sitemap serves it as <lastmod>, and a tag is not a change of the page. It
-- is also in an index, so leaving it alone lets the row change without touching any of them.
WITH outdated AS MATERIALIZED (
    SELECT j.id, c.collections
    FROM jobs j
    JOIN companies c ON c.slug = j.company_slug
    WHERE j.id = ANY(sqlc.arg(ids)::bigint[])
      AND j.closed_at IS NULL
      AND NOT j.is_private
      AND j.collections IS DISTINCT FROM c.collections
    ORDER BY j.id
    FOR NO KEY UPDATE OF j
), updated AS (
    UPDATE jobs
    SET collections = outdated.collections
    FROM outdated
    WHERE jobs.id = outdated.id
    RETURNING jobs.id, jobs.duplicate_of, COALESCE(jobs.posted_at, jobs.created_at) AS eff_posted_at
), queued AS (
    INSERT INTO search_outbox (job_id, job_posted_at)
    SELECT id, eff_posted_at FROM updated WHERE duplicate_of IS NULL
    ORDER BY id
    ON CONFLICT (job_id) DO UPDATE
        SET id = DEFAULT, created_at = now(), attempts = 0, last_error = '', failed_at = NULL
)
SELECT count(*)::bigint FROM updated;
