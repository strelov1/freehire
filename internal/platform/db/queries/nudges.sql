-- name: ListFollowUpCandidates :many
-- Active applications, for users with notifications enabled, whose last activity
-- falls inside the recency window (bounds the scan to an index range rather than
-- the whole table, and keeps a first deploy from detonating the entire historical
-- backlog as nudges). Returns the raw ingredients for silence.StateFor —
-- the silence verdict itself is a Go-side decision, not a SQL one, same as every
-- other silence-state reader in this codebase.
--
-- The activity clock is application_last_activity (0324), the one definition the
-- board, the drawer, the weekly digest and the ghost signal read. The JOIN below
-- still requires an OPEN posting: a closed application is settled by
-- SettleClosedApplications and is nobody's to chase.
SELECT a.user_id, a.job_id, a.stage,
       application_last_activity(a)::timestamptz AS last_activity_at,
       COALESCE(mail.suggestion_pending, false)::boolean AS has_pending_suggestion
FROM applications a
JOIN notification_settings ns ON ns.user_id = a.user_id AND ns.enabled
JOIN jobs j ON j.id = a.job_id AND j.closed_at IS NULL
LEFT JOIN LATERAL (
    SELECT bool_or(e.suggested_job_id = a.job_id AND e.application_id IS NULL)    AS suggestion_pending
      FROM emails e
     WHERE e.user_id = a.user_id
       AND e.suggested_job_id = a.job_id AND e.application_id IS NULL
       AND e.deleted_at IS NULL AND e.direction = 'incoming'
) mail ON true
WHERE a.applied_at IS NOT NULL
  AND application_last_activity(a) > now() - make_interval(days => sqlc.arg(window_days)::int);

-- name: ListInterviewPrepCandidates :many
-- stage_set events that moved an application into `interview`, for users with
-- notifications enabled, bounded to a recency window on occurred_at for the same
-- first-deploy reason as ListFollowUpCandidates. Retracted events are excluded —
-- a correction to the wrong employer never happened for nudge purposes either.
SELECT ev.user_id, ev.job_id, ev.occurred_at
FROM application_events ev
JOIN notification_settings ns ON ns.user_id = ev.user_id AND ns.enabled
WHERE ev.kind = 'stage_set'
  AND ev.signal = 'interview'
  AND ev.retracted_at IS NULL
  AND ev.job_id IS NOT NULL
  AND ev.occurred_at > now() - make_interval(days => sqlc.arg(window_days)::int);

-- name: SettleClosedApplications :one
-- Settle every active tracked application whose listing closed, regardless of
-- notification settings, application date, or closure age. The update guard is
-- rechecked under the row lock, preserving outcomes set concurrently by a user.
-- Lock matching jobs first so a concurrent reopen cannot leave a stale closure.
-- Source-verification withdrawal does not expire applications or announce closure.
-- Events and notification records commit with the transition. Only notifications
-- have a recency window, so repairing old tracker entries does not flood inboxes.
WITH locked AS (
    SELECT j.id, j.closed_at
    FROM jobs j
    WHERE j.closed_at IS NOT NULL
      AND j.closed_reason <> 'native_source_pending'
      AND EXISTS (
          SELECT 1 FROM applications a
          WHERE a.job_id = j.id
            AND (a.stage IN ('preparing', 'applied', 'screening', 'responded', 'interview', 'offer')
                 OR (a.stage IS NULL AND a.applied_at IS NOT NULL)))
    ORDER BY j.id
    FOR UPDATE OF j
), expired AS (
    UPDATE applications a
    SET stage = 'expired'
    FROM locked j
    WHERE j.id = a.job_id
      AND (a.stage IN ('preparing', 'applied', 'screening', 'responded', 'interview', 'offer')
           OR (a.stage IS NULL AND a.applied_at IS NOT NULL))
    RETURNING a.id, a.user_id, a.job_id, a.company_slug, j.closed_at
), events AS (
    INSERT INTO application_events (user_id, application_id, job_id, company_slug, kind, signal, occurred_at, source)
    SELECT user_id, id, job_id, company_slug, 'stage_set', 'expired', now(), 'system'
    FROM expired
), nudges AS (
    INSERT INTO application_nudges (user_id, job_id, kind, episode_key)
    SELECT e.user_id, e.job_id, 'job_closed', e.closed_at
    FROM expired e
    JOIN notification_settings ns ON ns.user_id = e.user_id AND ns.enabled
    WHERE e.closed_at > now() - make_interval(days => sqlc.arg(window_days)::int)
    ON CONFLICT (user_id, job_id, kind, episode_key) DO NOTHING
    RETURNING user_id, job_id, episode_key
)
SELECT count(*) FROM nudges;

-- The four auto-apply outcome scans below do not require notification_settings.enabled:
-- the candidate started the attempt, so its outcome is a transactional notice, not an
-- opt-in nudge (most auto-apply users never saved a notification rule). Delivery falls
-- back to email when they have no channel (Runner.channelsFor).

-- name: ListAutoApplySubmittedCandidates :many
-- application_events rows auto-apply itself wrote on a successful, unattended
-- submission (kind='applied', source='auto_apply' — distinct from a candidate's
-- own manual "did you apply?" confirmation, which is source='user'/'assistant').
-- The queue row that drove the submission is deleted in the same transaction that
-- writes this event, so this is the only durable trace to MATCH against. Bounded
-- to a recency window on occurred_at for the same first-deploy reason as the
-- other candidate scans.
SELECT ev.user_id, ev.job_id, ev.occurred_at
FROM application_events ev
WHERE ev.kind = 'applied'
  AND ev.source = 'auto_apply'
  AND ev.retracted_at IS NULL
  AND ev.job_id IS NOT NULL
  AND ev.occurred_at > now() - make_interval(days => sqlc.arg(window_days)::int);

-- name: ListAutoApplyBlockedCandidates :many
-- Queue entries cmd/auto-apply permanently parked: a required question its
-- unattended pass could not answer. blocked_at is write-once — nothing ever
-- clears or re-sets it for the same row (auto_apply_queue_claimable_idx excludes
-- any row once it is set) — so this can never re-observe a second, different
-- transition for the same row. Bounded to a recency window on blocked_at for the
-- same first-deploy reason as the other candidate scans.
--
-- failed_at IS NULL: a row can carry both markers (a lease-timeout race between a
-- park and a fail can land both on the same row — see AutoApplyQueueMetrics'
-- own comment, metrics.sql), and the dead-letter marker wins there, so it wins
-- here too — one nudge per attempt, not two contradictory ones.
SELECT q.user_id, q.job_id, q.blocked_at
FROM auto_apply_queue q
WHERE q.blocked_at IS NOT NULL
  AND q.failed_at IS NULL
  AND q.blocked_at > now() - make_interval(days => sqlc.arg(window_days)::int);

-- name: ListAutoApplyFailedCandidates :many
-- Queue entries cmd/auto-apply dead-lettered: attempts exhausted the retry budget,
-- or (Runner.deadLetterImmediately) the very first attempt already made the
-- question moot — an unconfirmed submission or a lost post-submit record are both
-- too risky to retry, not merely tried and failed. Same write-once guarantee as
-- blocked, via failed_at; wins over blocked_at where a row carries both (see
-- ListAutoApplyBlockedCandidates). Bounded to a recency window on failed_at for
-- the same first-deploy reason as the other candidate scans.
SELECT q.user_id, q.job_id, q.failed_at
FROM auto_apply_queue q
WHERE q.failed_at IS NOT NULL
  AND q.failed_at > now() - make_interval(days => sqlc.arg(window_days)::int);

-- name: ListAutoApplyReviewReadyCandidates :many
-- Queue entries waiting for the candidate's approval: tailored, previewed, undecided,
-- and neither parked nor dead-lettered (the predicate DeriveStatus calls
-- pending_review), on a job still open. The entry's created_at is the episode, so a
-- re-tailor that recomputes the preview does not nudge again. Bounded to a recency
-- window on created_at for the same first-deploy reason as the other candidate scans.
SELECT q.user_id, q.job_id, q.created_at
FROM auto_apply_queue q
JOIN jobs j ON j.id = q.job_id AND j.closed_at IS NULL
WHERE q.review_decision IS NULL
  AND q.tailored_cv_id IS NOT NULL
  AND q.resolved_preview IS NOT NULL
  AND q.blocked_at IS NULL
  AND q.failed_at IS NULL
  AND q.created_at > now() - make_interval(days => sqlc.arg(window_days)::int);

-- name: ListApplyPendingCandidates :many
-- Applications the candidate prepared (a CV tailored for the job, stage 'preparing') and
-- never sent, on a job still open, at least min_age_days old so somebody mid-way through
-- is left alone, and inside the window so a first deploy does not mail the backlog. The
-- application's created_at is the episode: one reminder per prepared application.
--
-- A cooldown per ACCOUNT, not per application: an account reminded within cooldown_days
-- matches nothing, so applications crossing min_age_days on different days still reach
-- one mail every few days rather than one a pass. Everything matched in the same pass
-- shares that pass's mail, because the runner batches by (account, kind).
--
-- No opt-in required: the candidate started each of these, like an auto-apply attempt,
-- and most accounts never saved a notification rule. An account whose activity group is
-- OFF is skipped, though: the activity unsubscribe link writes enabled = false, and a row
-- left false for any other reason is read the same way, since the two cannot be told apart.
--
-- The cooldown counts a reminder that is still pending or was delivered, from its
-- delivery when there was one: a cancelled reminder never reached anybody.
SELECT a.user_id, a.job_id, a.created_at
FROM applications a
JOIN jobs j ON j.id = a.job_id AND j.closed_at IS NULL
WHERE a.stage = 'preparing'
  AND a.applied_at IS NULL
  AND a.created_at < now() - make_interval(days => sqlc.arg(min_age_days)::int)
  AND a.created_at > now() - make_interval(days => sqlc.arg(window_days)::int)
  AND NOT EXISTS (
      SELECT 1 FROM notification_settings ns
       WHERE ns.user_id = a.user_id AND NOT ns.enabled)
  -- Auto-apply puts a job on the board at 'preparing' when an attempt starts, and has its
  -- own reminders for that attempt (review-ready, blocked, failed). A queue row of any
  -- state means auto-apply owns this application, so it is not one the candidate left.
  AND NOT EXISTS (
      SELECT 1 FROM auto_apply_queue q
       WHERE q.user_id = a.user_id AND q.job_id = a.job_id)
  AND NOT EXISTS (
      SELECT 1 FROM application_nudges n
       WHERE n.user_id = a.user_id AND n.kind = 'apply_pending'
         AND n.status <> 'cancelled'
         AND COALESCE(n.delivered_at, n.created_at) > now() - make_interval(days => sqlc.arg(cooldown_days)::int));

-- name: RecordNudge :execrows
-- Record one matched nudge candidate. The unique index on
-- (user_id, job_id, kind, episode_key) makes this idempotent — re-scanning the
-- same unchanged episode is a no-op — so MATCH can freely re-run over the same
-- candidates every pass without ever double-nudging. Returns the affected row
-- count (1 = newly recorded, 0 = already known).
INSERT INTO application_nudges (user_id, job_id, kind, episode_key)
VALUES (sqlc.arg(user_id), sqlc.arg(job_id), sqlc.arg(kind), sqlc.arg(episode_key))
ON CONFLICT (user_id, job_id, kind, episode_key) DO NOTHING;

-- name: ClaimDueNudges :many
-- Lease a batch of pending nudges, oldest first. FOR UPDATE OF n + SKIP LOCKED
-- lets overlapping worker passes take disjoint rows so a nudge fires at most
-- once; the lease predicate reclaims rows whose sender died (stale claimed_at).
-- Delivery happens OUTSIDE this transaction, so no network call is held under a
-- row lock. Mirrors ClaimDueReminders.
WITH claimable AS (
    SELECT n.id
    FROM application_nudges n
    WHERE n.status = 'pending'
      AND n.failed_at IS NULL
      AND (n.claimed_at IS NULL
           OR n.claimed_at < now() - make_interval(secs => sqlc.arg(lease_seconds)::int))
    ORDER BY n.created_at, n.id
    FOR UPDATE OF n SKIP LOCKED
    LIMIT sqlc.arg(batch_size)
), claimed AS (
    UPDATE application_nudges n
    SET claimed_at = now()
    FROM claimable c
    WHERE n.id = c.id
    RETURNING n.id, n.created_at
)
-- Sorted OUTSIDE the UPDATE. The CTE's ORDER BY only picks WHICH rows are claimed;
-- an UPDATE ... RETURNING is not obliged to emit them in that order, and the engine
-- groups the result into one message per (account, kind), listing the jobs in the
-- order it receives them. Mirrors ClaimDueReminders.
SELECT id FROM claimed ORDER BY created_at, id;

-- name: GetNudgeForDelivery :one
-- The re-check-before-send context for one nudge: the job display fields, the
-- user's live notification rule (enabled + channels — re-read live, not
-- snapshotted, so a change between MATCH and DELIVER takes effect immediately),
-- live destinations, the account's live quiet-hours window (timezone +
-- notification_settings' quiet_hours_start/end, checked by
-- internal/engage/deliverywindow before send), and the application's CURRENT
-- stage/last-activity/pending-suggestion so the worker can recompute the
-- triggering condition rather than trust what MATCH saw. job_open lets the
-- worker cancel a nudge for a job that has since closed. application_exists
-- distinguishes "no applications row at all" (untracked since MATCH) from "row
-- exists with a NULL stage" — the LEFT JOIN alone leaves stage NULL in both
-- cases, which would otherwise be judged as the active `applied` stage by
-- silence.ThresholdDays.
SELECT n.id, n.user_id, n.job_id, n.kind,
       j.title, j.company, j.public_slug, j.url,
       (j.closed_at IS NULL)::bool AS job_open,
       -- The same pending_review predicate ListAutoApplyReviewReadyCandidates matches on, so a
       -- review-ready nudge held by quiet hours or a retry is dropped once the entry is decided.
       -- created_at = episode_key: a re-queued entry is a new episode with its own nudge.
       EXISTS(SELECT 1 FROM auto_apply_queue q
               WHERE q.user_id = n.user_id AND q.job_id = n.job_id
                 AND q.created_at = n.episode_key
                 AND q.review_decision IS NULL AND q.tailored_cv_id IS NOT NULL
                 AND q.resolved_preview IS NOT NULL AND q.blocked_at IS NULL
                 AND q.failed_at IS NULL)::bool AS auto_apply_review_pending,
       COALESCE(n.episode_key = j.closed_at, false)::bool AS job_closed_episode_current,
       COALESCE(ns.enabled, false)::bool AS notifications_enabled,
       -- A missing row and an explicit enabled = false read the same above; apply-pending,
       -- sent without the opt-in, must still honour the second (the unsubscribe link).
       (ns.user_id IS NOT NULL)::bool AS has_notification_settings,
       COALESCE(ns.channels, '{}'::text[]) AS channels,
       ns.quiet_hours_start AS quiet_hours_start,
       ns.quiet_hours_end AS quiet_hours_end,
       a.stage,
       a.applied_at,
       (a.user_id IS NOT NULL)::bool AS application_exists,
       -- The same last-activity rule ListFollowUpCandidates matched on: the shared
       -- application_last_activity (0324), so the re-check before send reaches the verdict
       -- MATCH did. A missing applications row (LEFT JOIN, no match) yields NULL, as before.
       application_last_activity(a)::timestamptz AS last_activity_at,
       COALESCE(mail.suggestion_pending, false)::boolean AS has_pending_suggestion,
       mail_recipient(u.email, u.email_verified, u.last_active_at, u.banned_at)::text AS account_email,
       u.timezone AS timezone,
       tl.chat_id AS telegram_chat_id,
       (u.banned_at IS NULL AND EXISTS(SELECT 1 FROM user_push_tokens upt WHERE upt.user_id = n.user_id))::boolean AS has_push_device
FROM application_nudges n
JOIN jobs j ON j.id = n.job_id
JOIN users u ON u.id = n.user_id
LEFT JOIN notification_settings ns ON ns.user_id = n.user_id
LEFT JOIN applications a ON a.user_id = n.user_id AND a.job_id = n.job_id
LEFT JOIN telegram_links tl ON tl.user_id = n.user_id AND u.banned_at IS NULL
LEFT JOIN LATERAL (
    SELECT bool_or(e.suggested_job_id = n.job_id AND e.application_id IS NULL) AS suggestion_pending
      FROM emails e
     WHERE e.user_id = n.user_id
       AND e.suggested_job_id = n.job_id AND e.application_id IS NULL
       AND e.deleted_at IS NULL AND e.direction = 'incoming'
) mail ON true
WHERE n.id = $1;

-- name: MarkNudgeDelivered :execrows
-- Terminal success: flip a fired nudge to delivered so it leaves the pending scan
-- and is never sent again. Guarded on status='pending' for idempotency under a
-- worker retry that already delivered.
UPDATE application_nudges
SET status = 'delivered', delivered_at = now()
WHERE id = $1 AND status = 'pending';

-- name: CancelNudgeAtFire :execrows
-- Lazy cancellation at fire time: the worker's re-check found the triggering
-- condition no longer holds (a reply arrived, the stage moved on, the job closed,
-- or notifications were disabled since MATCH) — cancel instead of sending.
UPDATE application_nudges
SET status = 'cancelled'
WHERE id = $1 AND status = 'pending';

-- name: RecordNudgeDeliveryFailure :exec
-- Count a failed send: bump attempts, record the error, and dead-letter
-- (failed_at) once attempts reach the max. Mirrors RecordReminderDeliveryFailure.
UPDATE application_nudges
SET attempts   = attempts + 1,
    last_error = sqlc.arg(last_error),
    failed_at  = CASE
                     WHEN attempts + 1 >= sqlc.arg(max_attempts)::int THEN now()
                     ELSE NULL
                 END
WHERE id = sqlc.arg(id);

-- name: ReleaseNudgeClaim :exec
-- Release the lease without counting an attempt, so a soft-skipped send (no
-- usable destination on any configured channel) is retried promptly on a later
-- pass instead of waiting out the lease.
UPDATE application_nudges
SET claimed_at = NULL
WHERE id = $1;
