-- name: PromoteCopiesOfClosedJobs :one
-- Give the open copies of the postings that closed after `since` a new original, reading at most
-- max_entries of the change feed up to `until`; covered_to says how far it got. Search lists only
-- originals, so once one closes its open copies are listed nowhere until a marker pass elects another,
-- and the full passes (cmd/reindex) reach a company a few times a day at best, the fuzzy one once in
-- days. On 2026-12-25 some 65,000 open postings were waiting, 161 of them among the 3,054 MojeDelo had
-- open (freehire#4412).
--
-- This moves a group to its next original and judges nothing: the full passes stay the authority. The
-- next original is the oldest EXACT copy (role marker), whose text is the closed posting's own; without
-- one, the oldest similar copy (fuzzy marker). Oldest is MIN(id), the passes' own rule, so they agree
-- with it. It keeps no marker of either kind, and every other copy points at it, so nothing it could
-- point at can lead back to it.
--
-- These wait for the full passes, as before:
--   - a copy hidden behind the employer's own posting (aggregator marker): that posting closing says the
--     vacancy is probably over, which is no reason to list the relayed one sooner;
--   - copies of a posting a person closed or removed, or one closed because the employer's own posting is
--     listed: those reasons, and any reason added later, are not in the list below;
--   - a copy of a copy that had closed before the original did (7% of the postings waiting that day).
--
-- A group with a copy another transaction holds is left to a later read of the same closings: the copy may
-- be closing, and waiting for it could deadlock with a marker pass, which locks in an order of its own.
WITH page AS MATERIALIZED (
    SELECT c.job_id, c.kind, c.at
    FROM job_changes c
    WHERE c.at > sqlc.arg(since)::timestamptz AND c.at <= sqlc.arg(until)::timestamptz
    ORDER BY c.at
    LIMIT sqlc.arg(max_entries)::int
),
copies AS MATERIALIZED (
    SELECT j.id, j.duplicate_of AS original_id, j.duplicate_of_role IS NOT NULL AS exact
    FROM (SELECT DISTINCT job_id FROM page WHERE kind = 'closed') closing
    JOIN jobs o ON o.id = closing.job_id
    JOIN jobs j ON j.duplicate_of = o.id
    WHERE o.closed_at IS NOT NULL
      AND o.closed_reason IN ('unseen', 'expired', 'probe_expired', 'feed_removed', 'feed_empty',
                              'board_unreachable', 'board_gone', 'board_retired', 'twin_closed')
      AND j.duplicate_of_aggregator IS NULL
      AND j.closed_at IS NULL AND NOT j.is_private
),
held AS MATERIALIZED (
    SELECT j.id
    FROM copies c
    JOIN jobs j ON j.id = c.id AND j.duplicate_of = c.original_id AND j.closed_at IS NULL
    FOR NO KEY UPDATE OF j SKIP LOCKED
),
next_original AS (
    SELECT c.original_id, (array_agg(c.id ORDER BY c.exact DESC, c.id))[1] AS id
    FROM copies c
    LEFT JOIN held h ON h.id = c.id
    GROUP BY c.original_id
    HAVING count(h.id) = count(*)
),
moved AS (
    UPDATE jobs j
    SET duplicate_of_role  = CASE WHEN c.exact AND c.id <> n.id THEN n.id END,
        duplicate_of_fuzzy = CASE WHEN NOT c.exact AND c.id <> n.id THEN n.id END,
        updated_at         = now()
    FROM copies c
    JOIN next_original n ON n.original_id = c.original_id
    WHERE j.id = c.id
    RETURNING j.id, j.duplicate_of, COALESCE(j.posted_at, j.created_at) AS eff_posted_at
),
queued AS (
    INSERT INTO search_outbox (job_id, job_posted_at)
    SELECT id, eff_posted_at FROM moved WHERE duplicate_of IS NULL
    ON CONFLICT (job_id) DO NOTHING
)
SELECT count(*) FILTER (WHERE duplicate_of IS NULL)::bigint AS promoted,
       count(*)::bigint AS moved,
       COALESCE((SELECT max(at) FROM page HAVING count(*) = sqlc.arg(max_entries)::int),
                sqlc.arg(until))::timestamptz AS covered_to
FROM moved;
