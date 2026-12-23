-- WantApply's partner feed states no application deadline. The site crawl it replaced did, and
-- UpsertJob keeps a stored deadline when the crawl brings none, so a posting the feed still lists
-- would close as expired on its old date and no later refresh could reopen it. On prod 2026-12-23
-- all 1,649 open wantapply postings held such a deadline, 1,510 of them within 30 days.
--
-- Closed rows are cleared too: one the feed lists again must be able to reopen. Open ones go back
-- to search here, because a refresh that finds the rest of the posting unchanged queues nothing.
WITH cleared AS (
    UPDATE jobs
    SET application_deadline = NULL
    WHERE source = 'wantapply' AND application_deadline IS NOT NULL
    RETURNING id, COALESCE(posted_at, created_at) AS eff_posted_at,
        closed_at IS NULL AND duplicate_of IS NULL AND NOT is_private AS indexed
)
INSERT INTO search_outbox (job_id, job_posted_at)
SELECT id, eff_posted_at FROM cleared WHERE indexed
ON CONFLICT (job_id) DO UPDATE
    SET id = DEFAULT, created_at = now(), attempts = 0, last_error = '', failed_at = NULL;
