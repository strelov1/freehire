# Booking links

## Scope
A Pro or Ultra candidate turns on one unguessable link per application; a recruiter opens it,
sees 30-minute slots and books one with a name and an address, no account (GH issue 4915, epic
4912). Either side then cancels before the start (#4919). Layer 7 (`engage`). Tables
`booking_links` and `booking_link_bookings` (migrations 0287, 0302, 0355), queries in
`internal/platform/db/queries/booking_links.sql`. HTTP is `internal/api/handler/booking_links.go`
(contract `typespec/booking-links.tsp`), the public pages `web/src/routes/booking/[token]` and
its `cancel/`, the candidate's switch in the job drawer's History tab, the candidate's cancel
in `/my/interviews` and that tab (`CancelInterviewButton.svelte`).

## Always true
- **Slots come from `internal/engage/slots` only**, over the owner's shared hours
  (`engage/availability`: weekly rules, dated overrides, zone, meeting length 15/30/45/60,
  notice 0-168 h) minus their confirmed meetings in every product (booking links, mentor
  sessions as mentor or seeker, buddy mocks, other application interviews; no end = 30
  minutes; `booking_link` interviews counted once). An owner with no settings row and no
  rules keeps the default: Mon-Fri 10:00-18:00 in the link's zone, 30 minutes, 12 h notice.
  The horizon is always 14 days.
- A candidate with a connected Google Calendar grant also gets live primary-calendar
  free/busy checked on the list and again for the exact interval immediately before the
  booking write. Google returns only interval bounds. They filter whole slots, so a busy
  interval that ends off-grid does not move the grid. Without a calendar grant the local
  schedule still works. An unusable calendar grant or failed read returns 503, so a
  recruiter cannot book a time whose calendar availability is unknown.
- **A booking re-derives its slot** server-side and takes it only on an exact `Start.Equal`
  match. The EXCLUDE `booking_link_bookings_no_overlap` is what wins a race; its 23P01 (and
  the 40P01 retry that meets it) becomes `ErrSlotUnavailable`. Off-grid, taken, inside the
  notice, past the horizon and a lost race are ONE answer: 409 `slot_unavailable`.
- **The token is never stored.** 32 bytes from `crypto/rand` are the seed; the token is
  HMAC-SHA256(server key, seed) and only SHA-256 of the token is looked up by. The server key
  is `JWT_SECRET`, so the candidate sees the same URL every time and a database dump alone
  books nothing. A changed key re-points `token_hash` the next time the owner reads the link
  (`tokenFor`); URLs shared before the change stop resolving.
- **The public routes never name** the candidate, their address, the application id or other
  bookings. An unknown token and a link whose owner is no longer paid are the same 404.
- **Paid only.** Turning a link on calls `plan.Store.RequirePaid` first (402, nothing
  written); the public read and the booking ask again for the owner.
- **A booking shows on the application** through `UpsertApplicationInterview` in the same
  transaction: `ical_uid = 'booking:<id>'`, `source = 'booking_link'`, `confirmed`, and its
  `interview_scheduled` ledger event with source `system` (an anonymous booker is not the
  employer's pipeline, so it is not trusted for day math).
- A candidate who opted in to calendar invitations and holds a write grant gets an
  invitation queued inside the booking transaction. The worker claims one booking at a
  time, reuses its provider event ID across retries, waits for Meet, then invites the
  recruiter. The application's interview records the provider ID and Meet URL.
- The anonymous pair is throttled per IP at the gateway (`freehire-ops`, `/api/v1/booking/*`),
  and `POST .../bookings` refuses an encoded body before reading it (`refuseEncodedBody`).
- **Either side cancels before the start, and the slot reopens on the same statement.**
  `CancelBookingLinkBooking` flips `status` with three guards in its WHERE (`confirmed`,
  `starts_at > now()`, the owner's `user_id`) and marks the application's interview
  `cancelled` in the same transaction; the ledger's `interview_scheduled` stands, as it does
  for a cancellation read from a calendar. The EXCLUDE and `availability.Busy` are keyed on
  `status = 'confirmed'`, so nothing else frees the hour. A second cancellation, a begun
  meeting and a stranger's id are ONE answer: 404 `ErrNotFound`.
- **The candidate cancels by their interview's id** (`/me/booking-links/bookings/{interviewId}/cancel`,
  cookie): the lists that show the meeting show `application_interviews`, and `source =
  'booking_link'` is what makes the button appear. A meeting read from a calendar has no
  booking and is cancelled where it lives.
- **The recruiter cancels by the link and a manage token** (`/booking/{token}/bookings/{id}/cancel`,
  anonymous, in the confirmation email). The token is `HMAC-SHA256(JWT_SECRET, "booking-manage:"
  || id)`, derived on read and never stored, for the reason the link token is. A wrong one is
  403 `ErrForbidden` only after the link and the booking resolved; a booking the link does
  not name is 404, as the candidate's unknown interview is. The link is resolved as `Slots`
  does, so a lapsed owner is 404.
- **The recruiter is owed exactly one notice at a time** (`notice_kind`, `notice_next_at`):
  `'booked'` as the booking is written, replaced by `'cancelled'` when the candidate cancels —
  a recruiter must never be told "booked" after the meeting is gone — and never when they
  cancelled themselves (`cancelled_by`; the claim's mail is dropped, the notice acknowledged).
  `RunNotices` claims and
  sends it under a lease, as the calendar invitation does, and acknowledges by kind, so a
  `'booked'` in flight cannot clear the `'cancelled'` that replaced it. The mail is
  `emailprefs.GroupEssential`.
- **A cancellation removes the calendar event on the worker's next pass** (`calendar_cancel_at`,
  set whenever the booking has an event key, minted or not yet; `RunCancellations`). The
  event is named by the key, the same derivation the invitation uses, so an event Google
  minted before the record (a Meet still provisioning, a race) is removed too. An invitation
  still in flight holds its lease over the Google call, and the removal waits for it: a
  claim that lands after the cancel finds nothing to write and leaves the event alone, since
  the removal is still due and takes it on its next pass. An event another worker already
  recorded is a confirmed meeting's, and stands. Google removes the recruiter's copy with
  it. An event already gone is done, not failed. The deletion is never synchronous with the
  click: a Google outage must not turn a completed cancellation into a 503.
- **The two worker passes live where their credentials are.** `RunNotices` runs in
  `cmd/mentorship-remind`, which holds the mail transport (`.env.notify`); `RunCancellations`
  and `RunInvitations` in `cmd/interview-schedule`, which holds the Google OAuth client and
  token key. A recruiter cancelling is recorded for the candidate in the request
  (`NoticeQueries.RecruiterCancelled`, the bell); a candidate cancelling is mailed to the
  recruiter by the remind worker.

## Not here yet
A schedule editor (#4918), revoking by stage (#4920), turning a link off, a cancellation
reason, rescheduling.
