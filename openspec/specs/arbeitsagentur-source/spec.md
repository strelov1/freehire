# arbeitsagentur-source Specification

## Purpose

Read the first-party postings of the Bundesagentur für Arbeit, Germany's federal employment
agency, in whole professional fields, so that a posting closes here when it closes there.

## Requirements
### Requirement: Arbeitsagentur enumerates a professional field in full

The system SHALL provide an `arbeitsagentur` source adapter that queries the Bundesagentur für
Arbeit search API at `https://rest.arbeitsagentur.de/jobboerse/jobsuche-service/pc/v6/jobs`,
attaching the static public `X-API-Key: jobboerse-jobsuche` header. The adapter SHALL filter by the
`berufsfeld` professional-field value carried as the board's name, and SHALL paginate (`size=100`,
`page=1..N`) until the pages carry as many rows as the API states (`maxErgebnisse`). It SHALL
NOT bound the listing by publication date: a posting older than the bound would read as gone.

The adapter is a full board listing: a stored posting that finished crawls of its field stop naming
is closed. A crawl SHALL therefore fail when any page fails, when postings come with no total stated,
when the walk misses 1% or more of the highest total a page stated, or when a page states more than
the 10,000 the API can page through. A smaller gap is allowed because the API answers from index
copies that differ by a posting or two and order postings of one publication date differently.

The adapter is board-based (the `board` is the `berufsfeld`) and multi-company (each posting's
company is its `firma`); it carries neither the boardless nor the aggregator marker. The public
key is a constant, so the provider registers unconditionally.

#### Scenario: A berufsfeld board is walked to its end

- **WHEN** the adapter crawls a board whose `board` is a `berufsfeld` value
- **THEN** it requests the search API with that `berufsfeld` and the `X-API-Key` header, advancing
  `page` until the stated total is covered, with no publication-date filter

#### Scenario: An incomplete walk closes nothing

- **WHEN** a later page fails, the walk misses 1% or more of the highest stated total, postings come
  with no total stated, or a page states more than the 10,000 the API can page through
- **THEN** the crawl of that board fails and none of its postings are closed

### Requirement: Arbeitsagentur keeps only first-party postings

The adapter SHALL ask the API for the agency's own postings (`externestellenboersen=false`) and
SHALL drop any search result that still carries a non-empty `externeURL` — those postings are
re-listed from other boards and apply off-site.

#### Scenario: An externeURL re-list is dropped

- **WHEN** a search result carries a non-empty `externeURL`
- **THEN** the adapter yields no `Job` for it and continues with the remaining results

### Requirement: Arbeitsagentur reads the detail of new postings only

For a posting the catalogue already holds, the adapter SHALL yield a refresh by identity and make no
detail request. For each other posting, up to a per-run bound, it SHALL fetch
`https://rest.arbeitsagentur.de/jobboerse/jobsuche-service/pc/v4/jobdetails/<base64 of referenznummer>`
and map the posting to a normalized `Job` carrying `referenznummer` as its `ExternalID`, the page
`https://www.arbeitsagentur.de/jobsuche/jobdetail/<referenznummer>` as its URL,
`stellenangebotsTitel` as its title, `firma` as its company, the first `stellenlokationen` address
(`ort`, `region`, `land`) as its location, `datumErsteVeroeffentlichung` as its posted-at, and
`stellenangebotsBeschreibung` as its sanitized description.

The work mode SHALL be `remote` only when the detail states `homeofficeprozent` 100, `hybrid` for any
other posting with `homeofficemoeglich`, and unset without it.

A posting past the bound, or whose detail cannot be read, SHALL be left to a later run without
failing the crawl. The bound SHALL go to a random sample, so repeated runs reach every posting. A
detail answered 404 or 410 SHALL drop the posting. A crawl whose every detail request fails SHALL
fail.

#### Scenario: A first-party posting maps to a job

- **WHEN** the adapter meets a first-party posting the catalogue lacks and reads its detail
- **THEN** it yields one `Job` with `ExternalID` set to `referenznummer`, the jobdetail page as the
  URL, the title, company, location, publish date and description

#### Scenario: A stored posting costs no detail request

- **WHEN** the listing names a posting the catalogue already holds, open or closed
- **THEN** the adapter yields a refresh by identity, which keeps it open or reopens it

#### Scenario: Home office is hybrid unless it is the whole job

- **WHEN** a posting has `homeofficemoeglich: true` and its detail states no share, or one under 100%
- **THEN** the mapped `Job` has work mode `hybrid` and `Remote: false`

#### Scenario: A detail that cannot be read is retried later

- **WHEN** a new posting's detail request fails
- **THEN** the posting is not stored by this run, a later run reads it, and the crawl continues
