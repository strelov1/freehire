## Why

A meeting booked through a candidate's booking link (`internal/engage/bookinglink`,
GH #4915) can only be cancelled by deleting the event in the candidate's own Google
Calendar, and only when they connected one. The recruiter, who has no account, has no way to
cancel at all, and the candidate is not told when the meeting vanishes. The table was built for
cancellation (`status IN ('confirmed', 'cancelled')`, the EXCLUDE and the slot engine's busy
read both keyed on `status = 'confirmed'`) but nothing writes it. GH #4919.

## What Changes

- **Either party cancels before the start.** The candidate from their interviews page and
  from the application's History tab; the recruiter from a link in the confirmation email.
- **A recruiter confirmation email** at booking. Today the recruiter receives only a Google
  Calendar invitation, and only when the candidate opted in. The email carries the time,
  the candidate's booking link and the cancellation link, and is the only place that link
  exists.
- **The slot reopens on the same statement.** `CancelBookingLinkBooking` flips `status` in
  the booking's transaction and marks the application's interview `cancelled`; the ledger's
  `interview_scheduled` stands, as it does for a cancellation read from the calendar.
- **The calendar event is removed** when one was minted. The `interview-schedule` worker
  deletes it on its next pass; Google removes the recruiter's copy with it.
- **The other side is told.** A recruiter's cancellation records a notification-center row
  for the candidate; a candidate's cancellation mails the recruiter, who is not mailed their
  own. Both name the time in the reader's own zone.
- The public `/booking/[token]` page gains a cancel route for the recruiter's link.

## Not in this change

Revoking by stage (#4920), a schedule editor (#4918), turning a link off, a cancellation
reason, rescheduling.
