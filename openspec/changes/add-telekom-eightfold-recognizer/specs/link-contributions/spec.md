## ADDED Requirements

### Requirement: Recognize a Deutsche Telekom careers.telekom.com posting link

The system SHALL recognize a posting link on `careers.telekom.com` — matched on the EXACT
host — shaped `/<lang>/jobs/<slug>-<numeric posting id>` with locale `en` or `de`, a
lower-case slug (`a-z`, `0-9`, `-`) and a posting id of at least ten digits, as an
`eightfold` board whose id is `telekom-growthhub.eightfold.ai/telekom-growthhub.com`: the
tenant's vendor host and tenant domain, the `"<host>/<domain>"` form the eightfold ingest
adapter addresses boards by and the same board the generic `<tenant>.eightfold.ai`
recognition derives for the tenant, so both links name one board. The canonical URL SHALL collapse to the tenant's listing
(`https://telekom-growthhub.eightfold.ai/careers?domain=telekom-growthhub.com`), so every posting
link maps to one board. The careers host itself SHALL NOT be used as the board's host: its
edge proxy serves pages but answers 403 on every `/api` path, so a careers-host board would
fail its first crawl. Non-posting pages on the host (the `/en/jobs` listing, locale landing
pages, query-parametered listing links) SHALL be declined, and the mapping covers no other
host (`www.telekom.com` included).

#### Scenario: The submitted posting link is recognized

- **WHEN** a user submits
  `https://careers.telekom.com/en/jobs/machine-vision-trainee-m-f-d-563465375027473`
- **THEN** it derives source `eightfold`, board
  `telekom-growthhub.eightfold.ai/telekom-growthhub.com`, canonical
  `https://telekom-growthhub.eightfold.ai/careers?domain=telekom-growthhub.com`

#### Scenario: The German-locale spelling maps to the same board

- **WHEN** a user submits
  `https://careers.telekom.com/de/jobs/machine-vision-trainee-m-f-d-563465375027473`
- **THEN** it derives the same source, board, and canonical as the English-locale link

#### Scenario: The listing page is declined

- **WHEN** a user submits `https://careers.telekom.com/en/jobs`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: A query-parametered listing link is declined

- **WHEN** a user submits `https://careers.telekom.com/en/jobs?keywords=engineer`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: A foreign locale is declined

- **WHEN** a user submits `https://careers.telekom.com/fr/jobs/some-role-563465375027473`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: A posting path without a numeric id is declined

- **WHEN** a user submits `https://careers.telekom.com/en/jobs/some-role`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: The corporate host is not recognized

- **WHEN** a user submits
  `https://www.telekom.com/en/jobs/machine-vision-trainee-m-f-d-563465375027473`
- **THEN** nothing is derived — the mapping covers exactly `careers.telekom.com` — and the
  link falls to manual review
