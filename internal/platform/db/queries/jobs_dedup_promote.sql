-- name: PromoteCopiesOfClosedJobs :one
-- Give the open copies of the postings that closed after `since` a new original, reading about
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
-- A group with a copy another transaction holds is left to a later read of the same closings, and found is
-- then more than moved: the copy may be closing, and waiting for it could deadlock with a marker pass,
-- which locks in an order of its own. The activity row counts as held too: moving the marker writes it
-- (job_activity_state).
WITH page AS MATERIALIZED (
    SELECT c.job_id, c.kind, c.at
    FROM job_changes c
    WHERE c.at > sqlc.arg(since)::timestamptz AND c.at <= sqlc.arg(until)::timestamptz
    ORDER BY c.at
    -- WITH TIES: the next page begins after the last instant of this one.
    FETCH FIRST (sqlc.arg(max_entries)::int) ROWS WITH TIES
),
copies AS MATERIALIZED (
    SELECT j.id, j.duplicate_of AS original_id, count(*) OVER (PARTITION BY j.duplicate_of) AS group_size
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
    -- exact is read here, from the locked row: a pass may have just released the role marker.
    SELECT j.id, c.original_id, c.group_size, j.duplicate_of_role IS NOT NULL AS exact
    FROM copies c
    JOIN jobs j ON j.id = c.id AND j.duplicate_of = c.original_id AND j.closed_at IS NULL
    JOIN job_activity a ON a.job_id = j.id
    FOR NO KEY UPDATE OF j, a SKIP LOCKED
),
regrouped AS (
    -- Window functions, not a join with a query over the groups: the planner expects one locked row and
    -- would run that query again for each of the hundreds there are.
    SELECT h.id, h.exact, h.group_size,
           count(*) OVER (PARTITION BY h.original_id) AS held_copies,
           first_value(h.id) OVER (PARTITION BY h.original_id ORDER BY h.exact DESC, h.id) AS next_original
    FROM held h
),
moved AS (
    UPDATE jobs j
    SET duplicate_of_role  = CASE WHEN r.exact AND r.id <> r.next_original THEN r.next_original END,
        duplicate_of_fuzzy = CASE WHEN NOT r.exact AND r.id <> r.next_original THEN r.next_original END,
        updated_at         = now()
    FROM regrouped r
    WHERE j.id = r.id AND r.held_copies = r.group_size
    RETURNING j.id, j.duplicate_of, COALESCE(j.posted_at, j.created_at) AS eff_posted_at
),
queued AS (
    INSERT INTO search_outbox (job_id, job_posted_at)
    SELECT id, eff_posted_at FROM moved WHERE duplicate_of IS NULL
    -- A new entry even where one waits: a drain wave may have read the posting as a copy already.
    ON CONFLICT (job_id) DO UPDATE
        SET id = DEFAULT, created_at = now(), attempts = 0, last_error = '', failed_at = NULL
)
SELECT (SELECT count(*) FROM copies)::bigint AS found,
       count(*) FILTER (WHERE duplicate_of IS NULL)::bigint AS promoted,
       count(*)::bigint AS moved,
       COALESCE((SELECT max(at) FROM page HAVING count(*) >= sqlc.arg(max_entries)::int),
                sqlc.arg(until))::timestamptz AS covered_to
FROM moved;
