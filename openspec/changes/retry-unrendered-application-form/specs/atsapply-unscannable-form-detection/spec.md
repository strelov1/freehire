## MODIFIED Requirements

### Requirement: An unrecognized form layout parks the attempt instead of erroring

The system SHALL treat a job posting whose application form never appeared on the
platform's hosted application page within the page-load bound, with no human-verification
challenge and no closed-posting redirect to explain it, as a transient failure: it SHALL
retry the attempt on the transient-failure retry budget and SHALL record the page the
browser was on in the attempt's failure detail. The system SHALL NOT park such an attempt on
its first occurrence, and SHALL NOT attempt to fill or submit anything on a page whose form
did not render.

#### Scenario: A form that renders slowly once is retried

- **WHEN** a queued attempt's application form does not appear within the page-load bound,
  and the page shows neither a human-verification challenge nor a closed-posting redirect
- **THEN** the attempt is recorded as a transient failure naming the page, and a later run
  retries it
- **AND** nothing on the employer's page is filled in or submitted

#### Scenario: A form that never renders is eventually given up on

- **WHEN** every attempt within the transient-failure retry budget ends with the form not
  appearing
- **THEN** the attempt is dead-lettered like any other exhausted transient failure

### Requirement: An unscannable-form outcome does not consume the transient-failure retry budget

The system SHALL distinguish an attempt parked because its form is challenge-protected, and
an attempt withdrawn because its posting was closed, from an attempt that failed for a
transient reason. The system SHALL NOT apply its transient-failure retry or dead-letter
accounting to either — retrying against a form that will not stop being challenge-protected,
or a posting that no longer exists, cannot succeed.

#### Scenario: A run does not dead-letter an attempt parked for a challenge or withdrawn for a closed posting

- **WHEN** an attempt has been recorded as unresolved because its form is challenge-protected,
  or retired because its posting was closed
- **THEN** a subsequent run does not retry that attempt as a transient failure
- **AND** the attempt is not counted toward the threshold that dead-letters a repeatedly
  failing attempt

## ADDED Requirements

### Requirement: A closed posting withdraws the attempt without waiting for its form

The system SHALL recognise that the platform answered a posting's application page with its
closed-posting response — from where the browser landed after a redirect, or from the page
it rendered — and SHALL retire the attempt as withdrawn, recording a reason identifying the
closed posting in its history, without waiting for an application form that will not render.
It SHALL NOT park the attempt: a park asks for new data, and nobody can supply any for a job
that no longer exists. The system SHALL NOT treat a page of the same shape on any other host
as a closed posting, and SHALL NOT read an ordinary sentence about a job being unavailable as
one.

#### Scenario: A Greenhouse posting closed after it was queued

- **WHEN** a queued Greenhouse attempt's application page redirects to the board's job list
  with an error flag
- **THEN** the attempt is withdrawn with a reason identifying the closed posting
- **AND** no application is submitted, and the attempt is not retried

#### Scenario: The closed-posting page is rendered without an observable redirect

- **WHEN** the application form never appears within the page-load bound, and the captured
  page is the platform's closed-posting page rather than the application form
- **THEN** the attempt is withdrawn with a reason identifying the closed posting
- **AND** it is not classified as a form that merely rendered slowly

#### Scenario: A withdrawal never deletes an uncertain submission

- **WHEN** an attempt may already have reached the employer
- **THEN** it is not withdrawn, and the failure to withdraw it is reported

#### Scenario: The error page's footprint appears on a page that is not Greenhouse's

- **WHEN** the captured page is not on one of Greenhouse's hosted-form hosts
- **THEN** its HTML is not read as a closed posting, whatever it contains
- **AND** the attempt falls through to the challenge check and the unrendered-form retry

#### Scenario: A stale worker reports a closure for a claim it no longer holds

- **WHEN** a worker's claim has expired and another worker has reclaimed the attempt
- **AND** the first worker's late verdict is that the posting closed
- **THEN** it is not withdrawn, the failure is reported, and the in-flight attempt is untouched

#### Scenario: The platform answers that the posting no longer exists

- **WHEN** fetching a queued attempt's application form returns the platform's not-found
  answer and no stored form for the job stands in for it
- **THEN** the attempt is withdrawn with a reason identifying the closed posting, before any
  browser is opened
- **AND** any other fetch failure (transport, rate limit, server error, or a GraphQL
  execution error returned with HTTP 200) is still retried as a transient failure
