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

The system SHALL distinguish an attempt parked because its form is challenge-protected or its
posting was closed from an attempt that failed for a transient reason. The system SHALL NOT
apply its transient-failure retry or dead-letter accounting to a challenge-protected or
closed-posting outcome — retrying against a form that will not stop being
challenge-protected, or a posting that no longer exists, cannot succeed, so it SHALL be
treated the same as any other attempt correctly declining to guess.

#### Scenario: A run does not dead-letter an attempt parked for a challenge or a closed posting

- **WHEN** an attempt has been recorded as unresolved because its form is
  challenge-protected or its posting was closed
- **THEN** a subsequent run does not retry that attempt as a transient failure
- **AND** the attempt is not counted toward the threshold that dead-letters a repeatedly
  failing attempt

## ADDED Requirements

### Requirement: A closed posting parks the attempt without waiting for its form

The system SHALL recognise, from where the browser lands after opening a posting's
application page, that the platform redirected it to its closed-posting page (for
Greenhouse, the embedded job board with an error flag on the platform's own hosts), and SHALL
record the attempt as unresolved with a reason identifying the closed posting, without
waiting for an application form that will not render. The system SHALL NOT treat a page of
the same shape on any other host as a closed posting.

#### Scenario: A Greenhouse posting closed after it was queued

- **WHEN** a queued Greenhouse attempt's application page redirects to the board's job list
  with an error flag
- **THEN** the attempt is recorded as unresolved with a reason identifying the closed posting
- **AND** no application is submitted, and the attempt is not retried

#### Scenario: The platform answers that the posting no longer exists

- **WHEN** fetching a queued attempt's application form returns the platform's not-found
  answer and no stored form for the job stands in for it
- **THEN** the attempt is recorded as unresolved with a reason identifying the closed posting,
  before any browser is opened
- **AND** any other fetch failure (transport, rate limit, server error) is still retried as a
  transient failure
