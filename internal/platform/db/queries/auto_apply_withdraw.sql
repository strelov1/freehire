-- auto_apply_queue queries that RETIRE an attempt: one posting at a time, from the worker
-- that holds its claim. The claim, outcome and cancel queries this mirrors are in
-- auto_apply_queue.sql.
--
-- name: WithdrawAutoApplyEntry :one
-- Retires one attempt whose posting the BOARD reported closed, the way
-- CancelAutoApplyEntriesForClosedJobs does for attempts whose job our own catalogue closed:
-- delete, and record `cancelled` with the reason. The caller is the worker, on a row its own
-- claim leased, so there is no mid-submission window to refuse — the browser driver has
-- already come back with the verdict and nothing was submitted.
--
-- Fenced on the claim that produced the verdict (claimed_at). A wave claims more rows than
-- it has execution slots, so a row can outlive its lease before processing starts and a
-- concurrent run can reclaim it. A stale worker arriving late with "closed" must not delete
-- the replacement's in-flight attempt: it may already have pressed submit, and this row is
-- the only place that uncertainty can be recorded. Each claim is one statement stamping
-- now(), so a claim's timestamp identifies it; a reclaimed row carries the newer one.
--
-- An uncertain submission is still never deleted, for CancelAutoApplyEntry's reason.
--
-- Returns how many entries were deleted, read from the CTE rather than from the command
-- tag: the statement's own tag is that of the final SELECT, always 1 row, whether or not
-- anything was deleted. 0 means the entry is gone, was reclaimed, or is uncertain; the
-- caller reports that rather than assuming success.
WITH deleted AS (
    DELETE FROM auto_apply_queue q
    WHERE q.id = sqlc.arg(id)
      AND q.submit_uncertain_at IS NULL
      AND q.claimed_at = sqlc.arg(claimed_at)::timestamptz
    RETURNING q.id, q.user_id, q.job_id
), recorded AS (
    INSERT INTO auto_apply_events (user_id, job_id, queue_id, kind, detail)
    SELECT user_id, job_id, id, 'cancelled',
           jsonb_build_object('reason', sqlc.arg(reason)::text) FROM deleted
)
SELECT count(*) FROM deleted;

-- name: RetireAlreadyAppliedAutoApplyEntry :exec
-- Retires one attempt the employer's form turned away as a duplicate. Its event is its own kind,
-- not `submitted`: the employer holds the application and this attempt cannot say it sent it.
-- Not fenced on the claim, unlike a withdrawal: whoever holds the row now must not send it either.
WITH deleted AS (
    DELETE FROM auto_apply_queue q
    WHERE q.id = sqlc.arg(id)
    RETURNING q.id, q.user_id, q.job_id
)
INSERT INTO auto_apply_events (user_id, job_id, queue_id, kind)
SELECT user_id, job_id, id, 'already_applied' FROM deleted;
