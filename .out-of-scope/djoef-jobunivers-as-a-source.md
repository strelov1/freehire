# Djøf Jobs (jobunivers.dk) as a source

This project does not crawl Djøf's job board. Its postings come from `jobnet`, `jobindex` and
`jobdanmark`, which are crawled directly.

## Why this is out of scope

Checked live on 2026-12-04. Djøf's job board is Jobunivers (www.jobunivers.dk; job.djoef.dk does
not resolve, and djoef.dk/job lists only Djøf's own vacancies). It is a WordPress site whose
`/job/` listing showed 160 postings:

- **96 were Jobnet postings** (`/job/?jobnet=<id>`), rendered without a JobPosting of their own.
- **64 were posted on the board** (`/job/?job=<id>`, from the Jobmaskinen backend, with a full
  JobPosting). 61 of those 64 had an exact-title match among open `jobindex`, `jobnet` or
  `jobdanmark` postings; 3 did not.

An adapter would add about three postings.

Revisit if Jobunivers carries a large share of postings that the Danish feeds do not.

## Prior requests

- 2026-12-04: a request to add Akademikernes Jobbank and Djøf Jobs as Danish sources.
