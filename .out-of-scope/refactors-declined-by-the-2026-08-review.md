# Refactors declined by the architecture review of August 2026

The review of 2026-08-01 proposed several merges of look-alike code that its second reader then
rejected. The code stays as it is in the places below.

## Why this is out of scope

Each pair was read side by side. The reasons were checked against the code again on 2026-12-25.

- **One list of company facets for the SQL and the search index.** `companyFacets`
  (`internal/search/search/company.go`) names Meilisearch attributes, `ListCompanies` names SQL
  arguments. Driving one from the other makes the SQL layer depend on the index.
- **One shared handler for every endpoint that lists search hits.** Search, similar jobs, the feed
  and the assistant send different queries with their own limits and projections. Only a short
  loop over the hits repeats.
- **Moving the assistant's tools out of `internal/api/handler`.** The assistant is a facade over the
  use cases the HTTP surface exposes, and nothing outside the server uses its tools.
- **Running every board probe in `cmd/harvest-boards` through `adapterProber`.** The hand-written
  probers cost one request or return the employer's own name, which gates a guessed board. An
  adapter gives no such name.
- **One generic walk over paged listings for all adapters.** `pagedLinks` covers plain lists of
  links. The other walks differ in transport, first page, stop condition and error text, so a
  generic version needs more flags than the loops have lines.
- **One function that joins the experience bank with the CV structure.** `cv_seed.go` and
  `resume.go` differ on purpose when the bank cannot be read: the seed falls back to the roles in
  the structure, the résumé page shows none.

Revisit if one of these copies causes a bug, or a second caller needs the shared part.

## Prior requests

- #1505: the review itself, findings 3, 5, 6, 10, 11 and 23. The full text is in git history at
  `docs/reviews/2026-08-01-architecture-review.md`.
