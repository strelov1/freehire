-- name: UpsertBookingLink :one
-- Turn on the caller's booking link for one of their applications. Ownership is the SELECT:
-- someone else's application inserts nothing and returns no row, which reads as not found.
-- A second call keeps the seed (so the link the candidate already shared still works) and
-- takes the zone the browser sent this time.
INSERT INTO booking_links (user_id, application_id, token_seed, token_hash, zone)
SELECT a.user_id, a.id, sqlc.arg(token_seed), sqlc.arg(token_hash), sqlc.arg(zone)
  FROM applications a
 WHERE a.id = sqlc.arg(application_id) AND a.user_id = sqlc.arg(user_id)
ON CONFLICT (application_id) DO UPDATE SET zone = EXCLUDED.zone
RETURNING id, user_id, application_id, token_seed, token_hash, zone;

-- name: GetBookingLinkForApplication :one
SELECT id, user_id, application_id, token_seed, token_hash, zone
  FROM booking_links
 WHERE user_id = sqlc.arg(user_id) AND application_id = sqlc.arg(application_id);

-- name: GetBookingLinkByHash :one
SELECT id, user_id, application_id, token_seed, token_hash, zone
  FROM booking_links
 WHERE token_hash = sqlc.arg(token_hash);

-- name: GetBookingLinkByID :one
SELECT id, user_id, application_id, token_seed, token_hash, zone
  FROM booking_links
 WHERE id = sqlc.arg(id);

-- name: SetBookingLinkTokenHash :exec
-- Re-point a link at the token its seed now derives to, after the server key changed.
UPDATE booking_links SET token_hash = sqlc.arg(token_hash) WHERE id = sqlc.arg(id);

-- name: LockBookingLinkOwner :exec
-- One booking at a time per candidate, until the transaction ends. Concurrent inserts into
-- the GiST exclusion index can wait on each other, and Postgres then aborts one with 40P01.
SELECT pg_advisory_xact_lock(hashtextextended('booking_link_owner:' || sqlc.arg(user_id)::bigint::text, 0));

-- name: InsertBookingLinkBooking :one
-- The EXCLUDE booking_link_bookings_no_overlap is what refuses a taken slot. Every booking
-- owes its recruiter a confirmation; the worker claims and sends it.
WITH invitation AS (
    SELECT EXISTS (
        SELECT 1
        FROM users u
        JOIN gmail_connections gc ON gc.user_id = u.id
        WHERE u.id = sqlc.arg(user_id)
          AND u.banned_at IS NULL AND u.interview_calendar_invites_enabled
          AND gc.status = 'connected'
          AND sqlc.arg(calendar_write_scope)::text = ANY (gc.scopes)
    ) AS enabled
)
INSERT INTO booking_link_bookings (
    link_id, user_id, starts_at, ends_at, recruiter_name, recruiter_email,
    calendar_event_key, calendar_invitation_next_at, notice_kind, notice_next_at
)
SELECT sqlc.arg(link_id), sqlc.arg(user_id), sqlc.arg(starts_at), sqlc.arg(ends_at),
       sqlc.arg(recruiter_name), sqlc.arg(recruiter_email),
       CASE WHEN enabled THEN gen_random_uuid() END,
       CASE WHEN enabled THEN now() END,
       'booked', now()
FROM invitation
RETURNING id, calendar_event_key;

-- name: GetBookingLinkBooking :one
-- A recruiter's cancel link names its booking by the link it was booked through; the
-- service checks the manage token against the row this returns. The provider's event id
-- lives on the application's interview, read beside it.
SELECT b.id, b.user_id, b.starts_at, b.ends_at, b.recruiter_name, b.recruiter_email,
       b.status, b.calendar_invited_at,
       (SELECT i.provider_event_id FROM application_interviews i
         WHERE i.user_id = b.user_id AND i.ical_uid = 'booking:' || b.id::text) AS provider_event_id
  FROM booking_link_bookings b
 WHERE b.link_id = sqlc.arg(link_id) AND b.id = sqlc.arg(id);

-- name: GetBookingLinkBookingByInterview :one
-- The candidate cancels from the lists that show application_interviews; resolve the booking
-- behind one of their interviews. A meeting read from a calendar has no booking and no
-- cancel from here: it is cancelled where it lives.
SELECT b.id
  FROM booking_link_bookings b
  JOIN application_interviews i ON i.user_id = b.user_id AND i.ical_uid = 'booking:' || b.id::text
 WHERE i.user_id = sqlc.arg(user_id) AND i.id = sqlc.arg(interview_id);

-- name: GetBookingLinkOwner :one
-- The candidate as their own notice addresses them: the address the bell's mail goes to and
-- the zone their time is stated in.
SELECT u.email, u.timezone
  FROM users u
 WHERE u.id = sqlc.arg(user_id);

-- name: CancelBookingLinkBooking :one
-- Cancel before the meeting starts. Three guards in one statement, all load-bearing, as
-- mentorship's CancelMentorBooking: status='confirmed' makes a second cancellation match no
-- row; starts_at > now() refuses a meeting already begun; and user_id must be the link
-- owner's, which is what stops a stranger cancelling with a booking id alone. A no-row
-- result is reported as "not found" without saying which guard failed.
--
-- The recruiter is owed a cancellation notice in place of whatever they were owed: a
-- confirmation not yet sent is replaced (they must not be told "booked" after it is gone),
-- and a sent one is followed by the cancellation — unless they cancelled themselves, in
-- which case there is nothing to tell them and the notice is their own echo.
--
-- The event to remove is keyed by calendar_event_key, not calendar_invited_at: the key is
-- written as the booking is, and names the event before the invitation records it, so a
-- cancel that lands after Google minted the event but before the record (a race, or a Meet
-- still provisioning) still removes it.
UPDATE booking_link_bookings
SET status = 'cancelled', cancelled_at = now(), cancelled_by = sqlc.arg(cancelled_by)::text,
    notice_kind = 'cancelled', notice_next_at = coalesce(notice_next_at, now()),
    calendar_cancel_at = CASE WHEN calendar_event_key IS NOT NULL THEN now() END
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
  AND status = 'confirmed' AND starts_at > now()
RETURNING id, link_id, user_id, starts_at, ends_at, recruiter_name, recruiter_email,
          calendar_event_key, calendar_invited_at;

-- name: MarkBookingLinkInterviewCancelled :execrows
-- Mark, not delete, and leave the ledger's interview_scheduled standing: the scheduling
-- happened, as it does for a cancellation read from the candidate's calendar.
UPDATE application_interviews
SET status = 'cancelled', updated_at = now()
WHERE user_id = sqlc.arg(user_id)
  AND ical_uid = 'booking:' || sqlc.arg(booking_id)::bigint::text
  AND status <> 'cancelled';

-- name: ClaimBookingLinkNotice :one
-- Claim one notice at a time, as the calendar invitation below. A claimed row stays due
-- until the send is recorded, so a failed send retries after its lease. status comes along
-- so the sender can read notice_kind against the booking's state.
WITH due AS (
    SELECT b.id
    FROM booking_link_bookings b
    WHERE b.notice_next_at <= now()
    ORDER BY b.notice_next_at, b.id
    LIMIT 1
    FOR UPDATE OF b SKIP LOCKED
)
UPDATE booking_link_bookings b
SET notice_next_at = now() + interval '2 minutes'
FROM due
WHERE b.id = due.id
RETURNING b.id, b.link_id, b.starts_at, b.ends_at, b.recruiter_name, b.recruiter_email,
          b.notice_kind, b.cancelled_by;

-- name: RecordBookingLinkNotice :execrows
-- Acknowledge the kind that was sent, and only it. A cancel between the claim and this call
-- replaces a pending 'booked' with 'cancelled'; acknowledging by id alone would clear the
-- replacement and the recruiter would never learn of the cancellation. No row means the
-- notice is no longer the one sent, which is that replacement and not a failure.
UPDATE booking_link_bookings
SET notice_next_at = NULL, notice_kind = NULL
WHERE id = sqlc.arg(id) AND notice_kind = sqlc.arg(notice_kind)::text;

-- name: ClaimBookingCalendarCancellation :one
-- The mirror of ClaimBookingCalendarInvitation: a cancelled booking whose event may still
-- stand. The event is named by the booking's own key, the same way the invitation names the
-- event it creates, so a cancellation does not depend on the invitation having been recorded.
--
-- A cancellation does not take its task while an invitation claim is in flight (its lease
-- is still ahead): that Invite may still create the event after this pass looked and found
-- nothing, so the task stays due and the next pass, after the lease, removes the late event.
--
-- Unlike the invitation, no calendar-scope filter: an event that stands must go whatever
-- the connection's scopes are now, and a connection without the scope fails the deletion,
-- which retries after its lease rather than being skipped for good.
WITH due AS (
    SELECT b.id, b.calendar_event_key, gc.refresh_token_enc
    FROM booking_link_bookings b
    JOIN gmail_connections gc ON gc.user_id = b.user_id
    WHERE b.status = 'cancelled' AND b.calendar_cancel_at <= now()
      AND b.calendar_event_key IS NOT NULL
      AND (b.calendar_invitation_next_at IS NULL OR b.calendar_invitation_next_at <= now())
      AND gc.status = 'connected'
    ORDER BY b.calendar_cancel_at, b.id
    LIMIT 1
    FOR UPDATE OF b SKIP LOCKED
)
UPDATE booking_link_bookings b
SET calendar_cancel_at = now() + interval '2 minutes'
FROM due
WHERE b.id = due.id
RETURNING b.id, due.calendar_event_key, due.refresh_token_enc;

-- name: RecordBookingCalendarCancelled :execrows
UPDATE booking_link_bookings
SET calendar_cancel_at = NULL
WHERE id = sqlc.arg(id) AND status = 'cancelled';

-- name: RequeueBookingCalendarCancellation :exec
-- An invitation worker that outlived its lease may create the event after the removal ran and
-- found nothing. A confirmed booking matches no row, so its event stands.
UPDATE booking_link_bookings
SET calendar_cancel_at = now()
WHERE id = sqlc.arg(id) AND status = 'cancelled' AND calendar_event_key IS NOT NULL;

-- name: ClaimBookingCalendarInvitation :one
-- Claim one at a time so the lease covers the Google call rather than a whole batch.
-- A claimed row remains due for retry until the invitation is recorded.
WITH due AS (
    SELECT b.id, gc.refresh_token_enc
    FROM booking_link_bookings b
    JOIN users u ON u.id = b.user_id
    JOIN gmail_connections gc ON gc.user_id = b.user_id
    WHERE b.status = 'confirmed'
      AND b.starts_at > now()
      AND b.calendar_invitation_next_at <= now()
      AND u.banned_at IS NULL AND u.interview_calendar_invites_enabled
      AND gc.status = 'connected'
      AND sqlc.arg(calendar_write_scope)::text = ANY (gc.scopes)
      AND (sqlc.arg(pilot_user_id)::bigint = 0 OR b.user_id = sqlc.arg(pilot_user_id)::bigint)
      AND (sqlc.arg(pilot_recruiter)::text = '' OR lower(b.recruiter_email) = lower(sqlc.arg(pilot_recruiter)::text))
    ORDER BY b.calendar_invitation_next_at, b.id
    LIMIT 1
    FOR UPDATE OF b SKIP LOCKED
)
UPDATE booking_link_bookings b
SET calendar_invitation_next_at = now() + interval '2 minutes'
FROM due
WHERE b.id = due.id
RETURNING b.id, b.calendar_event_key, b.starts_at, b.ends_at, b.recruiter_email,
          due.refresh_token_enc;

-- name: RecordBookingCalendarInvitation :execrows
-- Retain the local interview identity and record the Google event and the Meet URL
-- together. A cancellation can subsequently resolve through the event key.
--
-- The booking is locked first, and on the same lock order a cancellation takes (booking,
-- then interview), so the two cannot deadlock against each other. Zero rows is a booking
-- no longer confirmed, or one another worker already recorded: both leave this claim with
-- nothing to write, and neither is a reason to touch the event.
WITH booked AS (
    SELECT b.id, b.user_id
    FROM booking_link_bookings b
    WHERE b.id = sqlc.arg(booking_id)
      AND b.status = 'confirmed'
      AND b.calendar_invitation_next_at IS NOT NULL
    FOR NO KEY UPDATE
),
interview AS (
    UPDATE application_interviews i
    SET provider_event_id = sqlc.arg(provider_event_id),
        join_url = sqlc.arg(join_url),
        updated_at = now()
    FROM booked b
    WHERE i.user_id = b.user_id
      AND i.ical_uid = 'booking:' || b.id::text
    RETURNING b.id
)
UPDATE booking_link_bookings b
SET calendar_invited_at = now(), calendar_invitation_next_at = NULL
FROM interview
WHERE b.id = interview.id;
