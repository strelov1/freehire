## Purpose

Crawls HireBridge-hosted career centers (recruit.hirebridge.com/?cid=<numeric company id>) into
the job catalogue via HireBridge's public `hbapi.hirebridge.com` JSON API — cid-scoped listing,
per-posting detail hydration.

## ADDED Requirements

### Requirement: Board-scoped crawl

The system SHALL provide a `hirebridge` source adapter that crawls one HireBridge-hosted
company's public career center into the catalogue. The board id is the numeric company id (the
`cid` parameter every page on `recruit.hirebridge.com` carries, which is also the `cid` the API
calls take). The adapter SHALL return one `Job` per open posting the company currently lists.

#### Scenario: A board yields all its live postings

- **WHEN** the adapter crawls a configured HireBridge board whose company currently has several
  live postings
- **THEN** it returns one `Job` per posting

#### Scenario: A company with no postings yields an empty crawl

- **WHEN** a configured board's company exists but currently lists no postings
- **THEN** the adapter completes the crawl with no postings rather than failing it

### Requirement: Double-encoded response bodies are decoded

The API answers with a JSON string whose contents are themselves a JSON document; the adapter
SHALL decode such a body twice, and SHALL also accept a body that is already a plain JSON
document.

#### Scenario: A double-encoded listing decodes

- **WHEN** the listing endpoint answers with the platform's JSON-string-wrapped array
- **THEN** the adapter reads the postings inside it

### Requirement: Unusable listing rows are excluded

The adapter SHALL exclude a listing row missing the identifiers (`joblistid`) or title its
catalogue row and canonical URL are built from.

#### Scenario: A row without a posting id is never returned

- **WHEN** a board's listing includes a row whose `joblistid` is absent
- **THEN** the adapter does not return a `Job` for that posting

### Requirement: Per-posting hydration

For each surviving posting not already ingested, the adapter SHALL fetch that posting's own
detail and map: the `<cid>_<joblistid>` identity to `ExternalID`; the constructed
`https://recruit.hirebridge.com/v3/CareerCenter/v2/details.aspx?cid=<board>&jid=<id>&locvalue=<loc>&language=`
address to the posting URL; the title; the employer name the listing states to the company
field; the HTML body to a sanitized description; the stated country to the posting's country
field; the stated department to the team field; the stated publish date to the posted date; and
the stated employment type to the controlled vocabulary. A posting already ingested SHALL be
re-listed as a liveness refresh carrying only identity, without a detail request.

#### Scenario: A posting with full detail maps completely

- **WHEN** a posting's detail fetch succeeds and states a description
- **THEN** the resulting `Job` carries the sanitized description alongside the listing's fields

#### Scenario: A failed detail fetch falls back to list-only

- **WHEN** one posting's detail fetch fails while the rest of the board's postings fetch
  successfully
- **THEN** that posting is still returned with its listing-stage fields (no description) and
  every other posting on the board is returned with full detail

#### Scenario: Every requested detail failing fails the crawl

- **WHEN** the listing names unseen postings and every detail fetch for them fails
- **THEN** the crawl returns an error rather than a list-only success, so board health sees
  the outage; a crawl that requested no detail (empty board, all postings seen) still succeeds

#### Scenario: A seen posting costs no detail request

- **WHEN** a listing returns a posting the catalogue already has
- **THEN** the adapter does not fetch its detail and marks the yielded job as a seen-refresh

### Requirement: Employment type from the stated picklist only

The adapter SHALL set a posting's employment type only from the platform's own `jobtypename`
field, mapped onto the controlled vocabulary, and SHALL leave it unset when the field is absent
or spells an unrecognized value.

#### Scenario: A stated employment type is published

- **WHEN** a listing row states "Full time" in `jobtypename`
- **THEN** the resulting `Job` carries the matching employment type

#### Scenario: An unrecognized employment type leaves the field unset

- **WHEN** a listing row states a `jobtypename` outside the vocabulary
- **THEN** the resulting `Job` carries no employment type

### Requirement: Apply URL only when the listing states one

The adapter SHALL mark a posting's application external only when the listing row carries an
`applyurl`, and SHALL leave it on-site otherwise. The adapter SHALL NOT issue a request to
discover an application form.

#### Scenario: A stated apply URL is published

- **WHEN** a listing row carries an `applyurl`
- **THEN** the resulting `Job` carries `ApplyExternal` and that URL

#### Scenario: A row without an apply URL stays on-site

- **WHEN** a listing row carries no `applyurl`
- **THEN** the resulting `Job` carries `ApplyOnSite` and no external apply URL

### Requirement: The listing is read whole

The listing endpoint returns a company's whole open catalogue in one response and ignores the
row-window parameters the career-center page sends; the adapter SHALL read that single response
as the board's listing and SHALL NOT page.

#### Scenario: No second listing request is issued

- **WHEN** the adapter crawls a board of any size
- **THEN** the crawl issues exactly one listing request for the board
