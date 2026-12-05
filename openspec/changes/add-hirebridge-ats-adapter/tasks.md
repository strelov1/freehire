## 1. Source adapter skeleton

- [ ] 1.1 Add `internal/ingest/sources/hirebridge.go`: `NewHirebridge(c hirebridgeHTTP) Source`
      constructor, `Provider() string` returning `"hirebridge"`, implementing `HydratingSource`.
- [ ] 1.2 Write failing unit test for the listing mapping (cid, jid, title, company, location,
      country, createdate, apply URL) against an `httptest`-style fake with the platform's
      double-encoded JSON envelope, then implement the mapping to pass it.

## 2. Envelope and listing

- [ ] 2.1 Write failing test: a body that is a JSON string containing JSON (the verified
      response shape) decodes; a body that is already a plain array decodes too.
- [ ] 2.2 Implement the double-decode envelope to pass it.
- [ ] 2.3 Write failing test: a known-but-empty cid and an unknown cid both answer `[]` and
      yield an empty crawl without failing the board.
- [ ] 2.4 Implement the empty-listing path to pass it.

## 3. Listing-stage filters

- [ ] 3.1 Write failing test: a row missing `joblistid` or `jobtitle` is excluded from the
      returned postings.
- [ ] 3.2 Implement the listing-stage filters to pass it.

## 4. Per-posting hydration

- [ ] 4.1 Write failing test: `FetchNew` calls the detail endpoint only for ids the `seen`
      callback reports unseen, and marks seen ones `SeenRefresh = true` without a detail call.
- [ ] 4.2 Implement hydration via the shared `fetchDetails` worker-pool helper to pass it.
- [ ] 4.3 Write failing test: a posting whose detail fetch errors is ingested list-only without
      aborting the rest of the board's hydration.
- [ ] 4.4 Implement per-posting error isolation to pass it.

## 5. Posting normalization

- [ ] 5.1 Write failing test mapping a full listing fixture to `Job`: `ExternalID` from
      `<cid>_<jid>`, canonical URL built as
      `https://recruit.hirebridge.com/v3/CareerCenter/v2/details.aspx?cid=<board>&jid=<id>&locvalue=<loc>&language=`,
      `Company` from `companyname`, `Countries` from the ISO code, `Team` from `busunitname`,
      `PostedAt` from the M/D/YYYY `createdate`.
- [ ] 5.2 Implement the base mapping to pass it.
- [ ] 5.3 Write failing test: the detail's description maps through `sanitizeHTML` into
      `Description`; `jobtypename` maps onto `EmploymentType` via the unit-word map; an
      unrecognized value leaves it unset rather than erroring.
- [ ] 5.4 Implement the detail mapping to pass it.

## 6. Apply URL

- [ ] 6.1 Write failing test: a listing row with an `applyurl` yields `ApplyExternal` +
      `ExternalApplyURL`; a row without one yields `ApplyOnSite` and no external URL.
- [ ] 6.2 Implement the apply mapping to pass it.

## 7. Registry and contracts

- [ ] 7.1 Register `NewHirebridge(c)` in `internal/ingest/sources/registry.go`.
- [ ] 7.2 Regenerate `web/src/lib/generated/contracts.ts` (`tools/gen-contracts`) so
      `SOURCE_VALUES` carries `hirebridge`.

## 8. Board recognition

- [ ] 8.1 Write failing tests in `internal/ingest/atsboard/board_recognize_cases2_test.go`: the
      posting (`details.aspx?cid=…&jid=…`), the lower-case path variant, and the board listing
      on `recruit.hirebridge.com` recognize as `(hirebridge, <cid>)`, collapsing to
      `https://recruit.hirebridge.com/v3/CareerCenter/v2/?cid=<cid>`.
- [ ] 8.2 Write failing tests: the bare `details.aspx` (no cid), an empty cid, a non-numeric
      cid, the vendor's login page, and the `hbapi.hirebridge.com` API host are NOT recognized.
- [ ] 8.3 Implement the `modeQuery` row + `queryBoards` entry to pass both.

## 9. Verification

- [ ] 9.1 Re-verify the live endpoints the adapter reads (listing on cid=7866, detail on a
      listing row, second consecutive read) answer as the design states.
- [ ] 9.2 Check `gofmt -l .`, `go vet`, `go test ./internal/ingest/...` are clean.
