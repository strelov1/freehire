## Context

`booking_link_bookings` holds a `status` column with a CHECK of `('confirmed', 'cancelled')`
and an EXCLUDE constraint partial on `status = 'confirmed'`; `availability.Busy` filters
`k.status = 'confirmed'`. Migration 0287 says so: "The WHERE keeps a future cancel (#4919)
from blocking the hour forever." So the slot engine needs no change; only a writer does.

The booking writes `application_interviews` (`ical_uid = 'booking:<id>'`, `source =
'booking_link'`) in the same transaction. The `interview-schedule` spec says a cancelled
meeting is marked, not deleted, and the ledger's `interview_scheduled` event stands. The
cancellation honours both.

## Goals / Non-Goals

**Goals:** either party cancels a future confirmed booking; the slot is offerable again at
once; the other side is told; a stranger learns nothing from any answer; the calendar event
goes away.

**Non-Goals:** a reason, rescheduling, cancelling from the Gmail agent's thread, bulk
cancellation when a link is turned off (that is the "turning a link off" item in the module's
"Not here yet").

## Decisions

### 1. One UPDATE, one transaction, two rows

`CancelBookingLinkBooking` is `UPDATE booking_link_bookings SET status = 'cancelled',
cancelled_at = now() WHERE id = $1 AND user_id = $2 AND status = 'confirmed' AND starts_at >
now() RETURNING ...`. The repository wraps it in a transaction and marks the interview
`cancelled` by `ical_uid = 'booking:<id>'` in the same one, so the booking and the
application's view can never disagree. The guards are load-bearing and read as one answer:

- `status = 'confirmed'`: a second cancellation matches no row.
- `starts_at > now()`: a meeting already begun is not cancellable; the recruiter showed up.
- `user_id = $2`: the link owner's account, which is what stops a stranger who guesses a
  booking id.

A no-row result is `ErrNotFound`, the same answer an unknown token gets, so a stranger
cannot tell "exists" from "does not". `cancelled_at` is new; a cancellation is a fact worth
dating when the History tab lists what happened to an application.

### 2. The recruiter's link is a signed manage token, not a stored secret

The recruiter has no account and no cookie. Their cancel link carries
`m = base64url(HMAC-SHA256(JWT_SECRET, "booking-manage:" || booking_id))`, derived on read
the way the link token is (`tokenFor`), and never stored. The server key is `JWT_SECRET`,
as the link token's is, so a database dump alone cancels nothing; a changed key is healed the
next time the booking is read, by the same `SetHash` path the link uses. Nothing is healed
for the manage token because nothing is stored: `Cancel` recomputes it from the booking id
on every call and compares with `hmac.Equal`.

Why not a random stored token: the booking table would grow a column and a hash for a
value derivable from the primary key under a secret the service already holds. The link
token itself needs a seed because it must be *unguessable to the candidate too* (it is shown
to them); the manage token is only ever shown to the recruiter.

### 3. The recruiter's notices are sent by the remind worker, not the handler

`Book` already queues a calendar invitation inside the booking transaction for a worker to
deliver. The confirmation goes the same way: the booking transaction sets `notice_kind =
'booked'`, and `RunNotices` sends it under a lease. A mailer failure in the HTTP path would
report a booked slot as failed; the lease and retry keep the booking's answer honest.

The pass lives in `cmd/mentorship-remind`, not beside the invitations in
`cmd/interview-schedule`: the remind worker is the one that holds the mail transport
(`.env.notify`), and the interview-schedule worker holds Google's credentials instead. Each
pass runs where its credentials are; neither worker gains a credential it did not have.

The email is `emailprefs.GroupEssential`: it is a commitment another person is holding an
hour for, so an unsubscribe link would be an offer that cannot be honoured — the rule buddy
mocks follow.

### 4. The calendar event is deleted on the worker's next pass

`InterviewWriter.Cancel(eventID)` issues `DELETE events/{id}?sendUpdates=all`. The service
records `calendar_cancel_at = now()` in the cancellation transaction whenever the booking
has an event key — the key is written as the booking is and names the event before any
invitation records it, so an event Google minted but the record has not caught up with (a
Meet still provisioning, a race with the record) is not left behind. `RunCancellations` (in
`cmd/interview-schedule`, beside the invitations, since both need Google) claims it and
derives the event id from the key exactly as the invitation does. The invitation worker
never removes an event: a claim that lands after the cancel is refused by the record and
leaves the event where it is, because the removal is still due and waits for the claim's
lease to run out before it looks, so a late-minted event is taken on the next pass. An event
another worker already recorded is a confirmed meeting's, and stands. Deleting synchronously
in the handler would couple a recruiter's click to Google's latency, and a Google outage
must not turn a completed cancellation into a 503. Google removes the recruiter's copy of
the event and notifies them itself.

### 5. Who is told

- **Recruiter cancels:** the candidate gets a notification-center row
  (`booking_link_cancelled`, dedup on the booking id), written in the request that
  cancelled. No mail: the candidate is signed in to the product that lists the meeting as
  cancelled, and the row is what the bell shows. The Gmail agent's thread is untouched — the
  agent's `reserve` re-reads the booking by `status = 'confirmed'` and falls through to its
  review end.
- **Candidate cancels:** the recruiter gets a mail, because they have no account and no
  other surface. It is the booking's notice, `notice_kind` flipped to `'cancelled'`, sent by
  the remind worker. It names the time in UTC saying so (a recruiter's zone is not known: the
  link's zone is the candidate's) and carries no reason (there is none to carry).

### 6. Two HTTP routes, one service method

- `POST /me/booking-links/bookings/{interviewId}/cancel` — cookie. The candidate, on
  `/my/interviews` and the History tab, by the interview the booking wrote.
- `POST /booking/{token}/bookings/{bookingId}/cancel` with body `{manage_token}` — anonymous;
  the gateway's per-address throttle on `/api/v1/booking/*` already covers it. The public page
  is `/booking/[token]/cancel?b=<booking>&m=<manage_token>`.

Both call `Service.Cancel`, naming who did (`cancelled_by`), which decides whether the
recruiter is mailed: a candidate's cancellation is news to them, their own is not. The public
one first resolves the link token as `Slots` does (`live`, so a lapsed owner's link is 404),
then the booking (404, as an unknown interview is to the candidate) and then the manage token.

## Risks / Trade-offs

- **A confirmation email the recruiter did not expect.** They booked with an address; a
  confirmation from the product is ordinary. It names the candidate's booking link, which
  the recruiter already holds.
- **The manage token is in an email.** A leaked email cancels one meeting before its start.
  That is the same exposure a calendar invitation has (anyone holding it can delete their
  own copy) and the damage is one lost slot, which reopens.
- **Cancellation is not immediate in the calendar.** Up to one worker period (a minute).
  The slot reopens at once, locally, because the EXCLUDE is keyed on `status`.

## Migration Plan

`0355_booking_link_cancel.sql` adds `cancelled_at`, `notice_kind` (CHECK `booked|cancelled`),
`notice_next_at` and `calendar_cancel_at` to `booking_link_bookings`, and one partial index for
the worker's two claims. No backfill: every existing booking already got its calendar
invitation and no confirmation, so every new column defaults to NULL and no worker touches an
existing row. Only `InsertBookingLinkBooking` sets `notice_kind`, for new bookings.

Rollback: the columns are additive and nullable; the code reads them with `Valid` guards.

### 3. One notice column, not two

`notice_kind` names the one notice a booking owes its recruiter at a time: `'booked'` as the
booking is written, replaced by `'cancelled'` when the candidate cancels. A recruiter must never
be told "booked" after the meeting is gone, so a cancellation replaces a pending confirmation
rather than queueing beside it, and follows a sent one. One claim query serves both.
