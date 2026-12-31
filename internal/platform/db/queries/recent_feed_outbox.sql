-- name: EnqueueRecentFeedOutbox :exec
-- Queue a job for the homepage's live "recently added" feed. Called by cmd/ingest
-- inside the same transaction as the job's upsert, only for a canonical, non-duplicate,
-- IT/tech posting (see cmd/ingest/store.go). ON CONFLICT keeps one entry per job, so a
-- job written again while its row is kept is not shown twice. clock_timestamp(), because the
-- default now() is the start of the transaction, and one that waited long for a lock would
-- commit a row that has expired already.
INSERT INTO recent_feed_outbox (job_id, created_at)
VALUES (sqlc.arg(job_id), clock_timestamp())
ON CONFLICT (job_id) DO NOTHING;

-- name: ListRecentFeedOutbox :many
-- The queued jobs that the calling process has not shown yet, oldest first, joined to jobs
-- for the fields the feed displays. company_slug rides along beside company:
-- recentfeed.Group buckets a same-company burst by the slug (the canonical company key,
-- see AGENTS.md, "Company key: normalize.CompanySlug") so two spellings of one employer's
-- name still collapse, while company (the display name) is what a card actually renders.
--
-- Every cmd/server process feeds its own visitors, and at least two run at all times (the
-- colors of a blue-green release). So reading a row leaves it for the others, and
-- DeleteExpiredRecentFeedOutbox removes it by its age.
SELECT j.id AS job_id, j.title, j.company, j.company_slug, j.public_slug
FROM recent_feed_outbox o
JOIN jobs j ON j.id = o.job_id
WHERE o.created_at > now() - make_interval(secs => sqlc.arg(kept_seconds)::int)
  AND NOT (o.job_id = ANY(sqlc.arg(shown)::bigint[]))
  AND j.closed_at IS NULL
  AND j.duplicate_of IS NULL
  AND NOT j.is_private
ORDER BY o.created_at
LIMIT sqlc.arg(batch_size);

-- name: DeleteExpiredRecentFeedOutbox :exec
-- Removes what ListRecentFeedOutbox no longer returns to anyone. FOR UPDATE SKIP LOCKED lets
-- several processes do it at the same moment.
DELETE FROM recent_feed_outbox
WHERE job_id IN (
    SELECT job_id
    FROM recent_feed_outbox
    WHERE created_at <= now() - make_interval(secs => sqlc.arg(kept_seconds)::int)
    FOR UPDATE SKIP LOCKED
);
