## 1. Source adapter skeleton

- [ ] 1.1 Add `internal/ingest/sources/workllama.go`: `NewWorkllama(c workllamaHTTP) Source`
      constructor, `Provider() string` returning `"workllama"`, declaring `FullBoardListing`.
- [ ] 1.2 Write failing unit test for the listing mapping (posting id, title, company,
      description, location, country, publish date, salary, employment type, engagement, work
      mode) against a fake with the platform's envelope, then implement the mapping to pass it.

## 2. Envelope and listing

- [ ] 2.1 Write failing test: `errorCode "1111"` (publishedJobs null) and `publishedJobs: []`
      both yield an empty crawl without failing the board.
- [ ] 2.2 Implement the empty-listing path to pass it.

## 3. Listing-stage filters

- [ ] 3.1 Write failing test: a row missing `jobPostingId` (zero) or `jobPostingName` is
      excluded from the returned postings.
- [ ] 3.2 Implement the listing-stage filters to pass it.

## 4. Pagination

- [ ] 4.1 Write failing test: a full page of 100 triggers the next page request, a short page
      stops the walk, and the requests carry the right `resultPage` sequence.
- [ ] 4.2 Implement the page walk to pass it.

## 5. Posting normalization

- [ ] 5.1 Write failing test mapping a full listing fixture to `Job`: `ExternalID` from the
      posting id, canonical URL
      `https://matrixcare.workllama.com/atsuser/jobdetails/<id>`, `Company` from
      `companyName`, `Description` through `sanitizeHTML`, `Countries` from
      `facility.country`, `PostedAt` from `jobPublishDTTM` (epoch ms), salary from
      low/high/currency/`jobPayUOMText`, `EmploymentType` from the `jobTypes` picklist,
      `Engagement` from the placement picklist, `WorkMode` from `isRemote`.
- [ ] 5.2 Implement the mapping to pass it.

## 6. Registry and contracts

- [ ] 6.1 Register `NewWorkllama(c)` in `internal/ingest/sources/registry.go`.
- [ ] 6.2 Regenerate `web/src/lib/generated/contracts.ts` (`make gen-contracts`) so
      `SOURCE_VALUES` carries `workllama`.

## 7. Board recognition

- [ ] 7.1 Write failing tests: the posting
      (`matrixcarejobs.agscandidateconnection.com/job/<slug>-<id>`), the bare-id spelling and
      a posting on the tenant's own `matrixcare.workllama.com` host are NOT recognized (the
      generic subdomain shape is deliberately out of scope; only the vanity host is).
      Vanity posting resolves to `(workllama, matrixcare)` collapsing to
      `https://matrixcare.workllama.com/atsuser/jobdetails/<id>`.
- [ ] 7.2 Write failing tests: the vanity portal's bare host, its `/search-jobs` listing page,
      a posting whose path lacks the numeric id, and OTHER `*.agscandidateconnection.com`
      hosts (bmo) are NOT recognized.
- [ ] 7.3 Implement the `board_custom_hosts.go` case to pass both.

## 8. Verification

- [ ] 8.1 Re-verify the live endpoints the adapter reads (listing on MATRIXCARE, detail on a
      listing row, second consecutive read) answer as the design states.
- [ ] 8.2 Check `gofmt -l .`, `go vet`, `go test ./internal/ingest/...` are clean.
