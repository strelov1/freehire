## ADDED Requirements

### Requirement: Either party may cancel a booking before it starts
The candidate who owns the link and the recruiter who booked through it SHALL each be able
to cancel a confirmed booking any time before its start. Cancellation SHALL record when it
happened, SHALL free the time at once, and SHALL mark the application's interview cancelled
while the ledger's `interview_scheduled` event stands. A booking that has already begun or
been cancelled SHALL NOT be cancellable again.

#### Scenario: A recruiter cancels from the confirmation
- **WHEN** a recruiter follows the cancellation link in their confirmation and confirms
- **THEN** the booking is cancelled and the slot is offered again on the link
- **AND** the application's interview is marked cancelled and the candidate is told

#### Scenario: A candidate cancels
- **WHEN** the candidate cancels a future booking from their interviews page or the
  application's History tab
- **THEN** the booking is cancelled, the slot is offered again, and the recruiter is told
  by email

#### Scenario: A cancelled booking does not block its own time
- **WHEN** a booking at 10:00 is cancelled and a recruiter then books 10:00 through the link
- **THEN** the booking succeeds

#### Scenario: A begun meeting cannot be cancelled
- **WHEN** either party attempts to cancel a booking whose start has passed
- **THEN** the system refuses and the booking's status is unchanged

#### Scenario: A second cancellation changes nothing
- **WHEN** either party cancels a booking that is already cancelled
- **THEN** the system answers as for an unknown booking and nothing further is written

#### Scenario: A stranger cannot cancel
- **WHEN** a request without the candidate's session or the recruiter's manage token names
  a booking
- **THEN** the system refuses, and its response does not reveal whether the booking exists

### Requirement: The recruiter receives a confirmation carrying the cancellation link
A booking SHALL queue a confirmation email to the recruiter's address, naming the meeting
time in the recruiter's zone when the link has one and in UTC saying so otherwise, with
the candidate's booking link and a cancellation link valid until the meeting starts. The
email SHALL be essential mail with no way to unsubscribe. A delivery that fails SHALL be
retried by the worker rather than fail the booking.

#### Scenario: The confirmation follows the booking
- **WHEN** a recruiter books a slot
- **THEN** the worker sends one confirmation to the booked address
- **AND** a second worker pass sends nothing more

#### Scenario: A cancelled booking is not confirmed afterwards
- **WHEN** a booking is cancelled before its confirmation is sent
- **THEN** no confirmation is sent

### Requirement: A cancelled meeting leaves the calendar
When a booking minted a calendar event, a cancellation SHALL remove it from the candidate's
calendar on the worker's next pass; the provider removes the recruiter's copy with it. A
booking that minted none SHALL have nothing to remove. A provider failure SHALL NOT undo the
cancellation and SHALL be retried.

#### Scenario: The event is removed
- **WHEN** a booking with a calendar invitation is cancelled
- **THEN** the worker deletes the event and records that it did
