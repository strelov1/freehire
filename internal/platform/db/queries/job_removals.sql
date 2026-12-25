-- name: RemoveJobPaid :many
-- Hides one posting someone paid to remove (internal/engage/jobremoval) and records the
-- payment, in one statement. Keyed by the checkout session: a replay (the webhook and the
-- reconciler both apply the same payment) records nothing and hides nothing again.
--
-- The posting is closed as 'employer_deleted', which jobs_read hides (0320), so its page,
-- shortcode links and /go/ answer 404. The row stays (applications reference it). The ingest
-- write paths (UpsertJob, TouchJob) never reopen that reason, so a re-listing at the source
-- does not bring it back. Its id is queued for removal from search like CloseJobByID does.
--
-- Returns the slug of the posting this call hid, nothing on a replay or for a posting that was
-- already gone; the caller purges the edge cache for each.
WITH recorded AS (
    INSERT INTO job_removals (job_id, stripe_session_id, payment_intent_id, amount_cents, payer_email)
    VALUES (sqlc.arg(job_id), sqlc.arg(stripe_session_id), sqlc.arg(payment_intent_id),
            sqlc.arg(amount_cents), sqlc.arg(payer_email))
    ON CONFLICT (stripe_session_id) DO NOTHING
    RETURNING job_id
), removed AS (
    UPDATE jobs
    SET closed_at     = COALESCE(closed_at, now()),
        closed_reason = 'employer_deleted',
        updated_at    = now()
    WHERE jobs.id IN (SELECT job_id FROM recorded)
      AND jobs.closed_reason <> 'employer_deleted'
    RETURNING jobs.id, jobs.public_slug
), queued AS (
    INSERT INTO search_delete_outbox (job_id)
    SELECT id FROM removed
    ON CONFLICT (job_id) DO NOTHING
)
SELECT public_slug::text FROM removed;

-- name: RemoveJob :one
-- Hides one posting for good the way RemoveJobPaid does, with no payment behind it: a moderator
-- found it is a scam (internal/engage/report). Returns the posting's slug, also when it was
-- already gone, so that repeating the call retries an edge purge that failed.
WITH removed AS (
    UPDATE jobs
    SET closed_at     = COALESCE(closed_at, now()),
        closed_reason = 'employer_deleted',
        updated_at    = now()
    WHERE jobs.id = sqlc.arg(id)
      AND jobs.closed_reason <> 'employer_deleted'
    RETURNING jobs.id
), queued AS (
    INSERT INTO search_delete_outbox (job_id)
    SELECT id FROM removed
    ON CONFLICT (job_id) DO NOTHING
)
SELECT jobs.public_slug FROM jobs WHERE jobs.id = sqlc.arg(id);
