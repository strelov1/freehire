# Rippling

## Two hosts, one API

`ats.rippling.com/api/v1/board/<board>/jobs[/<uuid>]` and the legacy
`api.rippling.com/platform/api/ats/v1/board/<board>/jobs[/<uuid>]` answer with
the same paths and JSON, posting links included. The first host is the one to
read: it also has the boards created on Rippling's newer ATS, which the legacy
host answers 404 ("Job Board not found") for.

Since 2026-12-17 Cloudflare challenges plain clients on the first host (403,
`cf-mitigated: challenge`), from the crawl host and from a residential address
alike. The legacy host still answers, so a refused listing is read from there,
and its details with it. Every board asks the first host again on every run:
once it stops refusing, the crawl is back on it without a change here.

## The legacy lists are current

A frozen copy would close live postings, so this was checked on 2026-12-23
against the catalogue as last read from the first host (15-17 December):

- 3,387 of the 3,508 live boards answer 200, with 35,125 listing rows against
  35,172 at that last read.
- 80 of 80 sampled postings that had left the lists answer 404 on their detail.
- 349 of 397 sampled postings listed there and not open with us were created
  after that read, on the boards that share no posting with it too.

## A 404 there is not a gone board

120 live boards answer 404 on the legacy host. 11 of them, `whitehatgaming`
among them, were read from the first host days before. So that 404 is never
`ErrBoardGone`, and the crawl reports the first host's refusal without quoting
it: `cmd/quality-audit` reads "status 404" in a board's last error as the
platform saying the board is gone. Those boards fail until the first host
answers again.

The same holds if the legacy host is ever switched off: the audit reads "no such
host" the same way, so that error is not quoted either.
