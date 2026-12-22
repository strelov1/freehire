# ATS adapters (`sources/ats`)

## Scope

The platform-keyed ATS family: one board is one employer's tenant on a hosted ATS, addressed
by the tenant's slug, read through the platform's public JSON board API. Today: `greenhouse`,
`lever`, `ashby` (plus `ashbygraphql`, its GraphQL fallback for boards the REST API refuses)
`pinpoint`, `breezy`, `recruitee`, `bamboohr` and `personio`. The rest of the family still lives in `sources` and moves
here one PR at a time (#4586).

## Always true

- **Import `sources/kit` (and `applyform`, for `Job.ApplyForm`) and nothing else of ingest.**
  `sources` imports this package for its registry, so importing `sources` back is a cycle;
  pipeline, boardcatalog and the other ingest packages are callers of adapters, never their
  dependencies (`.golangci.yml`, rule `sources-families`).
- **Registering is still one line in `sources.All`** (`registry.go`). An adapter here is
  exported (`NewGreenhouse`), not registered by itself.
- **The board-API adapters here are `FullBoardListing` and `EmptyBoardListing`**
  (`ashbygraphql`, a per-posting fallback, carries neither): each listing returns the board's
  whole posting array, and an answer without that array fails `Fetch` (`kit.ErrListingAbsent`).
  A new member earns both on the same evidence or says in a comment which it lacks and why.
  `TestMovedATSAdaptersKeepTheirMarkers` and `empty_board_listing_test.go` in `sources` hold
  the registry to it.
- **Capability markers are exported methods** (`func (greenhouse) FullBoardListing() {}`). The
  marker interfaces are in `sources/markers.go`; read their doc comments before granting one.
- **The platform-keyed adapters are read in one request**: `pinpoint`'s listing carries every
  posting's full body, so it needs no detail fan-out; `breezy`'s `/json` omits the description,
  so each body comes from the position page's JobPosting ld+json (`kit.LDJobPosting`).
- **BambooHR uses redirects to classify failed listing requests.** A request or decode error
  with a final URL off the board's careers path returns `kit.ErrBoardGone`. An empty final URL
  gives no redirect evidence, so the adapter returns the original failure.
  [BambooHR provider notes](../providers/bamboohr.md) record the redirect cases.
- **Personio falls back to `search.json` only after the XML feed returns HTTP 404.**
  English feeds and detail pages may fill missing descriptions without changing which
  positions the default listing includes. [Personio provider notes](../providers/personio.md)
  record the valid and invalid empty responses.
- **Ashby links a posting to the employer's careers page when its hosted site is off**, and
  never fails the fetch over it. [Ashby provider notes](../providers/ashby.md) record the
  checks and why a hosted-site 404 is not `kit.ErrBoardGone`.
- Provider notes: [greenhouse](../providers/greenhouse.md), [recruitee](../providers/recruitee.md).
  The rules every adapter meets are in [the sources reference](../AGENT-REFERENCE.md).

## What an adapter may yield

Moved from the sources reference (#4586): these rules' members are all platform-keyed ATS
adapters.


- **An adapter MAY yield the platform's application form (`Job.ApplyForm`), but only when its list endpoint already carries one** (today `recruitee` alone, see [providers/recruitee.md](../providers/recruitee.md)). Every other adapter leaves it nil, which is not a failure. **An adapter must never issue a request to fill it** — a form that costs a request would make a crawl's duration a function of board size, and the adapter cannot tell which postings are new anyway (that answer exists only after `UpsertJob`'s `ON CONFLICT` resolves). Those platforms — `greenhouse`, `ashby`, `workable`, `lever` — are captured after ingest by `cmd/capture-apply-form`; `applyform.NeedsRequestCapture` is the gate, and it and the fetcher registry read one map so the queue cannot fill with work nothing can drain. `adzuna`'s full description uses the same after-ingest queue shape (see [providers/adzuna.md](../providers/adzuna.md)).

- **An adapter MAY implement `CompanyDescriber` to yield its board's own company-level description**, fetched once per board crawl — never once per posting, since it is a fact about the board (`greenhouse` and `workable` today; see their notes — Ashby and Pinpoint expose no such field). Sanitize it through the same `sanitizeHTML` helper posting bodies use. The pipeline (`Runner.fillCompanyDescription`) calls it at most once per board — right after the adapter lookup, independent of whether that board's own `Fetch`/`FetchStream` succeeds, and **only when the Store says the company is due** (`CompanyDescriptionDue`: no `company_info.summary` yet AND no answered fetch recorded in `companies.company_description_checked_at` within `pipeline.CompanyDescriptionRefreshWindow`, 7 days). An answered fetch is recorded even when blank (only the stamp is written), so a board with no "about us" costs one request a week rather than one a run; a failed fetch records nothing and is retried next run. A non-empty result goes to `companies.company_info.summary` via the optional `CompanyDescriptionFiller` Store capability — never `tagline`, which stays reserved for the short, curated-style values the YC directory and the Wikipedia backfill produce. A blank field, an unimplemented interface, and a fetch failure are all "no description, no write"; none propagates.

