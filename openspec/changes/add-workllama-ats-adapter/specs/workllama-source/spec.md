## Purpose

Crawls WorkLLama-hosted candidate portals (tenant company code, e.g. MATRIXCARE) into the job
catalogue via WorkLLama's public `wl-jobs-svc` anonymous JSON API — companyCode-scoped listing
with descriptions, per-posting detail.

## ADDED Requirements

### Requirement: Board-scoped crawl

The system SHALL provide a `workllama` source adapter that crawls one WorkLLama tenant's public
candidate portal into the catalogue. The board id is the tenant's company code (the code the
tenant's own `*.workllama.com` subdomain spells, which the API takes as `companyCode`). The
adapter SHALL return one `Job` per open posting the tenant currently lists.

#### Scenario: A board yields all its live postings

- **WHEN** the adapter crawls a configured WorkLLama board whose tenant currently has several
  live postings
- **THEN** it returns one `Job` per posting

#### Scenario: A tenant with no postings yields an empty crawl

- **WHEN** a configured board's tenant exists but currently lists no postings
- **THEN** the adapter completes the crawl with no postings rather than failing it

### Requirement: The listing is paginated to its natural end

The listing endpoint paginates by `resultSize`/`resultPage` and answers a request beyond the
catalogue's end with a short page; the adapter SHALL walk pages of 100 postings until a page
returns fewer than 100 and SHALL NOT cap the page count in adapter code.

#### Scenario: A catalogue larger than one page is read whole

- **WHEN** a board's listing spans more than 100 postings
- **THEN** the crawl issues listing requests for every page until the first short page and
  returns the postings from all of them

#### Scenario: A small catalogue costs one request

- **WHEN** a board's listing fits in one page of 100
- **THEN** the crawl issues exactly one listing request for the board

### Requirement: The "no jobs" answer is an empty board

The API answers a filter matching nothing with `errorCode "1111"` and a null `publishedJobs`,
and answers a page beyond the end with an empty array; the adapter SHALL read both as zero
postings rather than a failure.

#### Scenario: An errorCode answer yields an empty crawl

- **WHEN** the listing endpoint answers with `errorCode "1111"` and no `publishedJobs`
- **THEN** the adapter completes the crawl with no postings

### Requirement: Unusable listing rows are excluded

The adapter SHALL exclude a listing row missing the numeric posting id or the title its
catalogue row and canonical URL are built from.

#### Scenario: A row without a posting id is never returned

- **WHEN** a board's listing includes a row whose `jobPostingId` is absent or zero
- **THEN** the adapter does not return a `Job` for that posting

### Requirement: Per-posting mapping

The adapter SHALL map, from each listing row: the posting id to `ExternalID`; the constructed
`https://<tenant>.workllama.com/atsuser/jobdetails/<id>` address to the posting URL; the
tenant's employer name to the company field; the HTML body to a sanitized description; the
facility's stated country to the posting's country field; the stated publish time to the
posted date; the stated pay range, currency and unit to the salary fields; and the stated
picklists to the controlled vocabularies.

#### Scenario: A posting with full detail maps completely

- **WHEN** a listing row states a description and structured fields
- **THEN** the resulting `Job` carries the sanitized description alongside the mapped fields

#### Scenario: An unrecognized picklist value leaves the field unset

- **WHEN** a row states an employment type, engagement or pay unit outside the mapped
  picklists
- **THEN** the corresponding `Job` field is left empty rather than guessed

### Requirement: Application stays on-site

WorkLLama's application is the SPA's own wizard at the posting's canonical address; the
adapter SHALL mark every posting on-site and SHALL NOT issue a request to discover an
application form.

#### Scenario: A posting is never marked external

- **WHEN** the adapter maps any listing row
- **THEN** the resulting `Job` carries `ApplyOnSite` and no external apply URL
