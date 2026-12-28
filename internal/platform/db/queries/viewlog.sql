-- View-log aggregation queries, used by cmd/rollup-views. The worker parses nginx
-- access logs off the request path (see internal/application/viewlog), then resolves slugs and
-- applies per-(day, job) unique counts here.

-- name: ResolveSlugsToJobIDs :many
-- Map public slugs to job ids. Unknown slugs are simply absent from the result, so
-- the worker skips views for jobs that no longer exist. The assistant's
-- `present_jobs` tool uses it for the same absence: a slug the model invented is
-- missing here, and is dropped from the deck rather than shown to the user.
SELECT id, public_slug
FROM jobs
WHERE public_slug = ANY(sqlc.arg('slugs')::text[]);

-- name: ApplyViews :exec
-- Add a chunk of per-(day, job) view counts to the daily rollup and to each job's total. The
-- arrays are parallel, one index per row, and no (day, job) pair may repeat within a chunk.
-- Both writes ADD, which is what lets a day spanning two rotated files sum right; the caller
-- runs a file's chunks in the transaction that marks the file processed, so none is added twice.
--
-- The nginx pass fills two of the three counts, not one plus a breakdown. `uniques` counts the
-- visitors who produced EITHER signal and is what GET /api/v1/stats/catalog reads, so it must not
-- move. `page_uniques` counts the visitors who opened the PAGE, the only bot-filtered signal of
-- the two. A visitor who did both is one visitor in each, so the two do not sum with an API count;
-- the only relation between them is page_uniques <= uniques. The agent pass fills `agent_uniques`
-- alone. A job's total is uniques + agent_uniques.
--
-- The new totals are NOT queued for the drain: cmd/rollup-views writes them to the index itself at
-- the end of the run (search.SetViewCounts). Queuing them re-built ~1.7M whole documents a day and
-- kept search_outbox from ever emptying (2026-11-14).
WITH v AS (
    SELECT unnest(sqlc.arg('days')::date[]) AS day,
           unnest(sqlc.arg('job_ids')::bigint[]) AS job_id,
           unnest(sqlc.arg('uniques')::integer[]) AS uniques,
           unnest(sqlc.arg('page_uniques')::integer[]) AS page_uniques,
           unnest(sqlc.arg('agent_uniques')::integer[]) AS agent_uniques
), daily AS (
    INSERT INTO job_daily_views AS d (day, job_id, uniques, page_uniques, agent_uniques)
    SELECT v.day, v.job_id, v.uniques, v.page_uniques, v.agent_uniques FROM v
    ON CONFLICT (day, job_id)
        DO UPDATE SET uniques       = d.uniques + EXCLUDED.uniques,
                      page_uniques  = d.page_uniques + EXCLUDED.page_uniques,
                      agent_uniques = d.agent_uniques + EXCLUDED.agent_uniques
)
INSERT INTO job_view_counts AS c (job_id, view_count)
SELECT v.job_id, sum(v.uniques + v.agent_uniques)::integer
FROM v
GROUP BY v.job_id
ORDER BY v.job_id
ON CONFLICT (job_id)
    DO UPDATE SET view_count = c.view_count + EXCLUDED.view_count;

-- name: FillJobViewCounts :execrows
-- Total every job's daily rows into an EMPTY job_view_counts: the first run after migration 0358,
-- or a rebuild after a TRUNCATE. A table with any row in it is left alone, without reading
-- job_daily_views.
INSERT INTO job_view_counts (job_id, view_count)
SELECT job_id, sum(uniques + agent_uniques)::integer
FROM job_daily_views
WHERE NOT EXISTS (SELECT 1 FROM job_view_counts)
GROUP BY job_id
HAVING sum(uniques + agent_uniques) > 0
ORDER BY job_id;

-- name: IsViewLogFileProcessed :one
-- Cursor read: has this rotated file (by content signature) been applied? The
-- signature is stable across rename and gzip, so a re-run recognizes the same file.
SELECT EXISTS(
    SELECT 1 FROM processed_view_logs WHERE signature = sqlc.arg('signature')
);

-- name: MarkViewLogFileProcessed :execrows
-- Cursor write: mark a rotated file applied. Idempotent — a concurrent/rerun mark
-- is a no-op. It reports whether THIS call claimed the file: the worker marks
-- first, inside the transaction that applies the counts, so a file is applied at most
-- once even when two runs race past the IsViewLogFileProcessed read.
INSERT INTO processed_view_logs (signature, filename)
VALUES (sqlc.arg('signature'), sqlc.arg('filename'))
ON CONFLICT (signature) DO NOTHING;

-- name: GetViewLogCursor :one
-- The last (job_id, day) key a version that committed a file in chunks applied from it. Nothing
-- writes view_log_cursors any more; a file it left half applied still has to resume from here.
SELECT job_id, day FROM view_log_cursors WHERE signature = sqlc.arg('signature');

-- name: GetJobViewCounts :many
-- The totals of the jobs a rollup run touched, for the index write that replaces the old per-view
-- search_outbox enqueue. Closed and duplicate postings are not left out: telling them apart takes a
-- random read of jobs per id (82 minutes of the run of 2026-12-24), while the index write skips a
-- document it does not hold and search never returns a closed one.
SELECT job_id, view_count FROM job_view_counts
WHERE job_id = ANY(sqlc.arg('ids')::bigint[]);
