-- name: RetractMovedInterviewEvent :execrows
-- Step 1 of recording a meeting: retract the live `interview_scheduled` event when the
-- meeting has moved to a DIFFERENT application since it was written.
--
-- UpsertApplicationInterview used to argue this could not happen — "an invitation belongs
-- to one application, so the application under a given meeting cannot move" — and that
-- premise is false. ListCalendarMatchCandidates reaches a meeting's identifier through
-- `emails.application_id`, and LinkEmailToJob rewrites that column; it is reachable from
-- POST /me/emails/:id/link and from the assistant's inbox_link tool. docs/agents/mail-stack.md
-- records one company auto-collecting 23 acknowledgements belonging to 23 other employers,
-- so mis-links are a documented, real condition, not a hypothetical one.
--
-- The damage was two-sided. The old event could not be corrected (RetractSupersededEmailEvent
-- is scoped to kind = 'employer_reply'), and the RIGHT one was never created either, because
-- the interview's source_ref never changed and the upsert's DO NOTHING therefore fired
-- against the correct application too. A month view drew the meeting under the right
-- employer and "Interview scheduled" under the wrong one, with the right application showing
-- no interview at all. migrations/0062 already states the rule this broke: retracted_at is
-- "Set when a link correction moves the fact to another employer".
--
-- Separate from the upsert, and run first, for the same snapshot reason
-- RetractSupersededEmailEvent documents: data-modifying CTEs all read the pre-statement
-- snapshot, so an insert folded in beside this would still conflict with the row being
-- retracted and silently record nothing.
UPDATE application_events ae
SET retracted_at = now()
FROM application_interviews ai
WHERE ai.user_id        = sqlc.arg(user_id)
  AND ai.ical_uid       = sqlc.arg(ical_uid)
  AND ae.user_id        = ai.user_id
  AND ae.kind           = 'interview_scheduled'
  AND ae.source_ref     = ai.id
  AND ae.retracted_at IS NULL
  -- Only when it actually moved. A re-sync of an unmoved meeting must leave the ledger
  -- alone: the scheduling happened once, and re-recording it would date the same fact
  -- twice.
  AND ae.application_id IS DISTINCT FROM sqlc.arg(application_id);

-- name: UpsertApplicationInterview :one
-- Record a meeting the sync attached to an application, or move the one already recorded,
-- and note in the ledger that the scheduling was observed.
--
-- The sync re-reads its whole window every run, so this must be idempotent: the unique
-- index on (user_id, ical_uid) makes a second sighting an update rather than a second row.
-- A meeting that moved carries a new time under the same identity, which is exactly what
-- the ledger could not have expressed.
--
-- The status is the matcher's tier rendered: `confirmed` when the invitation's identifier
-- attached it, `suggested` when only the title did. A confirmed meeting never falls back
-- to a suggestion; the identifier that linked it is a fact, and a later run that only
-- recognises the title has learned nothing new.
--
-- The ledger event rides in the same statement, the way MarkJobApplied's does, so the
-- appointment and the record of it being made cannot drift apart. Two things about it:
--
--   * It is dated by the OBSERVATION, not by the meeting. occurred_at means "when this
--     happened" and every day calculation reads it; a row dated in the future would turn
--     the record of a search into a schedule.
--   * source_ref is the interview's own id, which makes it idempotent by the ledger's
--     partial unique index — a re-sync, and a reschedule, add no second event. The
--     scheduling happened once.
--   * It is written for a CONFIRMED meeting only. A row in this ledger carrying an
--     application id IS a link, into an append-only table with no retraction path for
--     this kind — and the rule is that only the invitation's own identifier may link. A
--     title match is a guess offered to the candidate; letting it write here would make
--     "Q3 ramp-up planning" a permanent, unremovable interview against an application to
--     an employer called Ramp.
WITH saved AS (
    INSERT INTO application_interviews (
        user_id, application_id, ical_uid, provider_event_id, starts_at, ends_at,
        title, join_url, status, source
    )
    VALUES (
        sqlc.arg(user_id), sqlc.arg(application_id), sqlc.arg(ical_uid),
        sqlc.arg(provider_event_id), sqlc.arg(starts_at), sqlc.narg(ends_at),
        sqlc.arg(title), sqlc.arg(join_url), sqlc.arg(status), sqlc.arg(source)
    )
    ON CONFLICT (user_id, ical_uid) DO UPDATE
    SET application_id    = EXCLUDED.application_id,
        provider_event_id = EXCLUDED.provider_event_id,
        starts_at      = EXCLUDED.starts_at,
        ends_at        = EXCLUDED.ends_at,
        title          = EXCLUDED.title,
        join_url       = EXCLUDED.join_url,
        status         = CASE
                             WHEN application_interviews.status = 'confirmed' THEN 'confirmed'
                             ELSE EXCLUDED.status
                         END,
        updated_at     = now()
    RETURNING id, user_id, application_id, status
), noted AS (
    INSERT INTO application_events (
        user_id, application_id, job_id, company_slug, kind, signal, occurred_at, source, source_ref
    )
    SELECT s.user_id, s.application_id, a.job_id, a.company_slug,
           'interview_scheduled', '', now(), sqlc.arg(event_source)::text, s.id
      FROM saved s JOIN applications a ON a.id = s.application_id
     WHERE s.status = 'confirmed'
    -- DO NOTHING is right only because RetractMovedInterviewEvent ran first. A re-sync of
    -- an unmoved meeting must add no second event — the scheduling happened once — and the
    -- source_ref does not change when a meeting is rescheduled, so this conflict is exactly
    -- that case.
    --
    -- It used to be justified by "the application under a given meeting cannot move", which
    -- was false: the identifier reaches the application through emails.application_id, a
    -- column a link correction rewrites. That made this DO NOTHING suppress the CORRECT
    -- event too. The retract above is what removes the stale row from this partial index,
    -- so the corrected event can be written.
    ON CONFLICT (user_id, kind, source_ref) WHERE source_ref IS NOT NULL AND retracted_at IS NULL
    DO NOTHING
)
SELECT id FROM saved;

-- name: CancelApplicationInterview :execrows
-- Mark a meeting cancelled. Deliberately not a delete: a candidate who remembers an
-- interview on Thursday and finds an empty Thursday cannot tell a cancellation from a
-- calendar that failed to load. The scheduling still happened, and the ledger's
-- `interview_scheduled` stands.
-- Matched on EITHER identifier, because a cancellation may carry only one. A live event
-- names the meeting by its iCalUID; a deleted one is documented to carry just the
-- provider's own `id`, which is why that is stored alongside.
UPDATE application_interviews
SET status = 'cancelled', updated_at = now()
WHERE user_id = sqlc.arg(user_id)
  AND status <> 'cancelled'
  AND (ical_uid = sqlc.arg(event_id)
       OR (provider_event_id <> '' AND provider_event_id = sqlc.arg(event_id)));

-- name: ListCalendarMatchCandidates :many
-- The caller's applications a meeting could belong to, each with the identifiers of the
-- invitations already linked to it.
--
-- One query per candidate rather than one lookup per calendar event: a sync window holds
-- far more events than a person has applications, and internal/application/calmatch is pure over what
-- it is handed. The UID array is what makes the deterministic tier possible — the mail
-- matcher already tied those invitations to these applications, so a calendar entry
-- carrying the same identifier is provably the same meeting.
--
-- Deleted mail still contributes its identifier. Deletion hides the message; it does not
-- un-schedule the meeting it announced, the same position the ledger takes on a deleted
-- reply.
SELECT a.id AS application_id,
       coalesce(
           array_agg(em.ical_uid) FILTER (WHERE em.ical_uid IS NOT NULL AND em.ical_uid <> ''),
           '{}'
       )::text[] AS ical_uids
  FROM applications a
  LEFT JOIN emails em ON em.application_id = a.id AND em.user_id = a.user_id AND em.direction = 'incoming'
 WHERE a.user_id = sqlc.arg(user_id)
 GROUP BY a.id, a.company_slug, a.role_title
 ORDER BY a.id;

-- name: ListApplicationInterviewsInRange :many
-- One caller's meetings over a date range, for the tracking calendar's second layer.
--
-- Cancelled meetings are returned and marked rather than filtered: the view shows them
-- struck through, because a silently missing interview reads as a fault. source tells a
-- booking-link meeting, the only kind the candidate can cancel from here, apart from the
-- rest (the others are read from a calendar and cancelled there).
SELECT i.id, i.application_id, i.ical_uid, i.starts_at, i.ends_at, i.title, i.join_url,
       i.status, i.source, a.company_slug, a.role_title, j.public_slug AS job_slug
  FROM application_interviews i
  JOIN applications a ON a.id = i.application_id
  LEFT JOIN jobs j    ON j.id = a.job_id
 WHERE i.user_id    = sqlc.arg(user_id)
   AND i.starts_at >= sqlc.arg(from_at)
   AND i.starts_at <= sqlc.arg(to_at)
 ORDER BY i.starts_at, i.id;

-- name: ListApplicationInterviews :many
-- One application's meetings, oldest first: the application panel's list, where
-- ListApplicationInterviewsInRange paints a month. Same columns so the two views agree.
SELECT i.id, i.application_id, i.ical_uid, i.starts_at, i.ends_at, i.title, i.join_url,
       i.status, i.source, a.company_slug, a.role_title, j.public_slug AS job_slug
  FROM application_interviews i
  JOIN applications a ON a.id = i.application_id
  LEFT JOIN jobs j    ON j.id = a.job_id
 WHERE i.user_id        = sqlc.arg(user_id)
   AND i.application_id = sqlc.arg(application_id)
 ORDER BY i.starts_at, i.id;

-- name: UpsertCalendarGrant :exec
-- Store the grant a calendar consent produced, and record that it now covers the calendar.
--
-- Three things this deliberately does not do. It does not touch `email`: a candidate who
-- already connected a mailbox keeps its address, and one who granted only the calendar has
-- none to record — the calendar flow never reads the Gmail profile, because that needs the
-- mail scope they may not have given.
--
-- It records what Google says the grant covers, verbatim. Unioning was the first attempt
-- and can only ever grow: a candidate who revokes at Google and then reconnects mail alone
-- would keep a calendar scope they no longer hold, cal-sync would take the resulting 403
-- as a revoked grant, and the SHARED status would break the mailbox they had just
-- reconnected — once per cron tick, forever. The consent is incremental, so the token from
-- either flow already reports everything granted; the authoritative answer is the one to
-- store. A caller that could not read the scopes passes the empty list and this keeps what
-- it had, because absence of evidence is not evidence of revocation.
--
-- And it does not distinguish insert from update, because both mean the same thing here:
-- this person has granted us their calendar.
INSERT INTO gmail_connections (user_id, email, refresh_token_enc, status, scopes)
VALUES (sqlc.arg(user_id), '', sqlc.arg(refresh_token_enc), 'connected', sqlc.arg(scopes)::text[])
ON CONFLICT (user_id) DO UPDATE
SET refresh_token_enc = EXCLUDED.refresh_token_enc,
    status            = 'connected',
    scopes            = CASE
                            WHEN cardinality(EXCLUDED.scopes) > 0 THEN EXCLUDED.scopes
                            ELSE gmail_connections.scopes
                        END;

-- name: ListCalendarConnections :many
-- The candidates whose grant actually covers the calendar. The scope check belongs in the
-- query rather than in the worker's loop: a connection that cannot answer is not a
-- connection to retry, and calling the API to find that out costs a quota unit per user
-- per run for an answer we already hold.
SELECT user_id
  FROM gmail_connections
 WHERE status = 'connected'
   AND sqlc.arg(calendar_scope)::text = ANY (scopes)
 ORDER BY user_id;
