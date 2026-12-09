## ADDED Requirements

### Requirement: A Greenhouse email security code is read from the candidate's connected Gmail

When a Greenhouse application runs through the browser-use fallback and the candidate has a
Gmail connection in the `connected` state, the system SHALL instruct the agent to stop
without typing anything when the page asks for a security code sent by email, and SHALL keep
that run's browser open for a bounded time. On that stop the system SHALL search the
candidate's Gmail for Greenhouse's security-code email received after the run started,
SHALL extract the code, and SHALL start a follow-up run in the same session that only enters
that code into the code field and submits. The system SHALL NOT log or store the code.

#### Scenario: The code arrives and the application is submitted

- **WHEN** the agent stops on Greenhouse's security-code prompt for a candidate with a
  connected Gmail, and the code email arrives within the wait
- **THEN** a follow-up run in the same session enters the code and submits
- **AND** the attempt's outcome is the follow-up run's outcome

#### Scenario: No code arrives in time

- **WHEN** the agent stops on the security-code prompt and no code email is found within the wait
- **THEN** no follow-up run starts and the attempt parks with the reason
  `email_security_code_required`

#### Scenario: The candidate has no connected Gmail

- **WHEN** the candidate has no Gmail connection, or it needs re-consent
- **THEN** the agent's task is unchanged and a security-code prompt parks the attempt as before
