-- name: ClaimSearchDeleteOutboxBatch :many
-- Claim a batch of live, unleased removals by stamping claimed_at.
--
-- Claims retain missing rows: removal needs only the document id. The worker's
-- PrepareSearchDeletions cancels stale removals for open public canonical jobs
-- immediately before sending a wave to Meilisearch.
--
-- Claim order is insertion order (the id index), not freshest-first. Indexing sorts by
-- job_posted_at because a searcher notices a missing new posting sooner than a missing old
-- one; for removal one stale document is as wrong as another, so the simpler order wins and
-- the partial index serves it directly.
--
-- FOR UPDATE OF o locks only queue rows; SKIP LOCKED lets concurrent workers take disjoint
-- rows; the lease predicate reclaims entries whose worker died (stale claimed_at), so no
-- separate reaper process is needed.
WITH claimable AS (
    SELECT o.id, o.job_id
    FROM search_delete_outbox o
    WHERE o.failed_at IS NULL
      AND (o.claimed_at IS NULL
           OR o.claimed_at < now() - make_interval(secs => sqlc.arg(lease_seconds)::int))
    ORDER BY o.id
    FOR UPDATE OF o SKIP LOCKED
    LIMIT sqlc.arg(batch_size)
)
UPDATE search_delete_outbox o
SET claimed_at = now()
FROM claimable c
WHERE o.id = c.id
RETURNING o.id, o.job_id, o.attempts;

-- name: CompleteSearchDeleteOutbox :exec
-- A job may reopen while its Meilisearch removal is in flight. Atomically queue
-- its current content for restoration before forgetting the removal. Missing or
-- closed jobs need no restoration, and private/repost rows must not be published.
WITH completed AS (
    DELETE FROM search_delete_outbox
    WHERE id = ANY(sqlc.arg(ids)::bigint[])
    RETURNING job_id
)
INSERT INTO search_outbox (job_id, job_posted_at)
SELECT j.id, COALESCE(j.posted_at, j.created_at)
FROM completed c JOIN jobs j ON j.id = c.job_id
WHERE j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private
ON CONFLICT (job_id) DO NOTHING;

-- name: RecordSearchDeleteOutboxFailure :one
-- Record a failed attempt against one entry, dead-lettering it once it passes max_attempts so
-- a permanently poisonous entry stops being reclaimed by the lease forever.
--
-- Returns failed_at so the caller reads the dead-letter decision back rather than recomputing
-- it, which is what keeps the threshold in one place. Mirrors RecordSearchOutboxFailure.
--
-- Dead letters are never reaped, as in every outbox here: the row is the only record that a
-- removal was abandoned (freehire_queue_dead_letters{queue="search_delete_outbox"}), and a
-- vanished job row is no reason either, since its document still has to leave the index. While
-- the row sits, ON CONFLICT (job_id) DO NOTHING keeps the posting from being queued again; the
-- next full `make reindex` streams only OPEN jobs, so the stale document leaves regardless. If
-- the gauge ever shows this, re-arm in the closing queries in jobs.sql (ON CONFLICT ... DO
-- UPDATE clearing failed_at) rather than deleting rows.
UPDATE search_delete_outbox
SET attempts   = attempts + 1,
    claimed_at = NULL,
    last_error = sqlc.arg(last_error),
    failed_at  = CASE WHEN attempts + 1 >= sqlc.arg(max_attempts)::int THEN now() ELSE NULL END
WHERE id = sqlc.arg(id)
RETURNING failed_at;

-- name: PrepareSearchDeletions :many
-- Cancel obsolete removals and requeue their current content before acknowledging
-- them. Lock only the reopened job rows for this statement: a concurrent close
-- waits, then inserts a NEW removal whose id an old acknowledgment cannot delete.
-- Closed and duplicate public jobs retain documents with visibility markers;
-- missing or private rows require physical removal.
WITH reopened AS MATERIALIZED (
    SELECT j.id, j.posted_at, j.created_at
    FROM jobs j
    WHERE j.id = ANY(sqlc.arg(job_ids)::bigint[])
      AND j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private
    ORDER BY j.id
    FOR UPDATE OF j
), cancelled AS (
    DELETE FROM search_delete_outbox o
    USING reopened r
    WHERE o.job_id = r.id
    RETURNING o.job_id
), requeued AS (
    INSERT INTO search_outbox (job_id, job_posted_at)
    SELECT r.id, COALESCE(r.posted_at, r.created_at)
    FROM reopened r JOIN cancelled c ON c.job_id = r.id
    ON CONFLICT (job_id) DO NOTHING
)
SELECT requested.id::bigint AS job_id,
       (j.id IS NULL OR COALESCE(j.is_private, false))::boolean AS hard_delete,
       (j.closed_at IS NOT NULL)::boolean AS is_closed,
       (j.duplicate_of IS NOT NULL)::boolean AS is_duplicate
FROM unnest(sqlc.arg(job_ids)::bigint[]) AS requested(id)
LEFT JOIN jobs j ON j.id = requested.id
WHERE NOT EXISTS (SELECT 1 FROM reopened r WHERE r.id = requested.id);
