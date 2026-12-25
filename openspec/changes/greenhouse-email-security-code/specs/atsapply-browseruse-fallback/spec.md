## ADDED Requirements

### Requirement: A Greenhouse email security code is read from the candidate's connected Gmail

When a Greenhouse application runs through the browser-use fallback and the candidate's Gmail
is `connected` with `gmail.readonly`, the system SHALL instruct the agent to stop without
typing anything when the page asks for a security code sent by email, and SHALL keep that
run's browser open for a bounded time. On that stop the system SHALL search the candidate's
Gmail for Greenhouse's security-code email received after the run started, SHALL extract the
code, and SHALL start a follow-up run in the same session that only enters that code and
submits. Only one such attempt per candidate SHALL be in flight.

#### Scenario: The code arrives and the application is submitted

- **WHEN** the agent stops on Greenhouse's security-code prompt for a candidate with a
  connected Gmail, and the code email arrives within the wait
- **THEN** a follow-up run in the same session enters the code and submits
- **AND** the attempt's outcome is the follow-up run's outcome

#### Scenario: No code arrives in time

- **WHEN** the agent stops on the security-code prompt and no code email is found within the wait
- **THEN** no follow-up run starts and the attempt parks with the security-code reason

#### Scenario: The candidate has no readable Gmail

- **WHEN** the candidate has no Gmail connection, it needs re-consent, or it lacks `gmail.readonly`
- **THEN** the agent's task is unchanged and a security-code prompt parks the attempt as before

#### Scenario: Another attempt of the same candidate is in flight

- **WHEN** a code-aware attempt of the candidate is already running
- **THEN** the second attempt runs the unchanged task, so it never reads the other's code

### Requirement: An emailed-code attempt never hides a submission or keeps the code

The system SHALL NOT log the code or store it in its own records, including a parked
attempt's reason. A follow-up whose creation fails without a definite refusal SHALL be
reported unconfirmed, never parked. Once a code-aware run is over and no follow-up will use
its browser, the system SHALL end the session.

#### Scenario: The follow-up's creation answer is lost

- **WHEN** creating the follow-up run fails with a server or transport error
- **THEN** the attempt is unconfirmed and its session is left to lapse

#### Scenario: The follow-up's report repeats the code

- **WHEN** the follow-up parks with a report that contains the code
- **THEN** the stored reason carries a placeholder instead of the code

#### Scenario: The attempt is finished

- **WHEN** a code-aware run ends without a code prompt, or no follow-up will start, or the
  follow-up has finished
- **THEN** the session is ended so its kept-alive browser stops billing
