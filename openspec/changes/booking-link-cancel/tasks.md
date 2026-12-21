## 1. Schema and queries

- [x] 1.1 `migrations/0355_booking_link_cancel.sql`: `cancelled_at`, `cancelled_by` (CHECK `candidate|recruiter`), `notice_kind` (CHECK `booked|cancelled`), `notice_next_at`, `calendar_cancel_at`; one partial worker index.
- [x] 1.2 `queries/booking_links.sql`: `InsertBookingLinkBooking` sets `notice_kind='booked'`; `CancelBookingLinkBooking` (three guards, replaces the notice, sets the deletion); `MarkBookingLinkInterviewCancelled`; `GetBookingLinkBooking`, `GetBookingLinkBookingByInterview`, `GetBookingLinkByID`, `GetBookingLinkOwner`; `ClaimBookingLinkNotice`/`Record`; `ClaimBookingCalendarCancellation`/`Record`.
- [x] 1.3 `queries/application_interviews.sql`: `source` on both list queries; `make sqlc`.

## 2. Service (`internal/engage/bookinglink`)

- [x] 2.1 `Service.Cancel(CancelInput)`: candidate by interview id, recruiter by link token + booking id + `ManageToken` (HMAC, never stored). `ErrNotFound` for every no-row, the recruiter's unknown booking included; `ErrForbidden` only after link and booking resolved.
- [x] 2.2 `QueriesRepository.Cancel`: one transaction, UPDATE + interview mark; `Booking`, `BookingByInterview`, `Owner`, `ByID`.
- [x] 2.3 `notices.go`: `RunNotices`, `RunCancellations`, `NoticeQueries` (claims, records, `RecruiterCancelled` for the bell), `Mailer` (essential mail, confirmation carries link + cancel link, cancellation carries neither; zone stated, UTC saying so).
- [x] 2.4 `GoogleCalendar.Cancel`; `calsync.InterviewWriter.Cancel` (DELETE `sendUpdates=all`; 404 and 410 are done).
- [x] 2.5 Tests: unit (`Cancel` both sides, manage token keyed on the server key, `RunNotices`/`RunCancellations` retry, `Mailer` renders), integration (`TestCancelFreesTheSlotMarksTheInterviewAndRefusesASecond`: slot reopens and re-books, interview marked, ledger stands, notice replaced, second/stranger 404, wrong token 403), `calsync` cancel.

## 3. HTTP and contract

- [x] 3.1 `typespec/booking-links.tsp`: `BookingLinkCancelBody`, `cancelBookingLinkInterview` (cookie), `cancelBookingLinkBooking` (NoAuth). `typespec/timeline.tsp`: `source?` on `ScheduledInterview`. `make api-contract`.
- [x] 3.2 `handler/booking_links.go`: both routes, `ErrForbidden` → 403, `RecruiterCancelled` recorded in the request (logged, never fails the cancel). `apptimeline.Interview.Source` on the wire.

## 4. Workers

- [x] 4.1 `cmd/mentorship-remind`: `RunNotices` (it holds the mail transport).
- [x] 4.2 `cmd/interview-schedule`: `RunCancellations` (it holds Google). `docs/agents/workers/engage.md` for both.

## 5. Web

- [x] 5.1 `api-methods/booking.ts`: `cancelBookingLinkInterview`, `cancelBookingLinkBooking`.
- [x] 5.2 `CancelInterviewButton.svelte` (+ messages, spec): inline two-step ask; 404 worded as "begun or already cancelled".
- [x] 5.3 `JobDrawerHistory.svelte` + `JobDrawer.svelte`: the button on a confirmed, future `booking_link` meeting; `oncancelled` reloads.
- [x] 5.4 `/my/interviews`: the button on upcoming `booking_link` meetings; reload on cancel.
- [x] 5.5 `/booking/[token]/cancel`: server load checks the query shape only (the public slots read would ask Google for live availability, which this page does not need); page asks once, submits with the manage token, words 403/404 as "nothing left to cancel".

## 6. Documentation

- [x] 6.1 `bookinglink/AGENTS.md`: #4919 leaves "Not here yet"; the cancellation rules under "Always true".
