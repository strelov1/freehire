## Context

Board-submission id 666 is a posting on `jobs.bt.com`, BT Group's careers site. The
recognizer declines it: the SuccessFactors rows in `atsBoards` cover only vendor-hosted
sites (`*.jobs.hr.cloud.sap`, `*.jobs2web.com`), and the custom-career-host table has no
row for the host. The adapter, however, is host-agnostic: a board is whatever host string
is configured, and the adapter fetches `https://<board>/job_sitemap.xml` plus per-job
detail pages.

## Goals

- Recognize posting links on `jobs.bt.com` without touching the adapter.
- Decline every non-posting page on the host, and every other host.

## Non-Goals

- No new provider, no schema change, no crawl-configuration change.

## Design

**Where the row lives.** `recognizeCustomCareerHost` — the table for verified employer
domains whose board is derived from outside the URL's own vendor marks (precedents:
`careers.arnoldclark.com` → Firefish RSS, `apply.ford.com` → Oracle CX_1,
`careers.telekom.com` → Eightfold tenant on its API host). Here the derivation is trivial:
the careers host IS the board, exactly like the SAP-hosted SuccessFactors sites.

**The gate.** `btJobPath` matches `^/(?:(?i:[a-z0-9-]+)/)?job/(?i:[a-z0-9._%~&'+-]+)/(?i:[0-9]{4,}(?:-[a-z]{2}_[a-z]{2})?)/?$`:

- the optional first segment is the brand tenant (`BT`, `BTGroup`, `EE`, `Openreach`);
  the sitemap also lists tenant-less postings (`/job/...`), so the segment is optional;
- the last segment is the posting id — digits, optionally suffixed with a locale
  (`-en_GB`), which is how the submitted link spells it;
- the slug class carries `.`, `%~`, `&`, `'`, `+`, `-`: sitemap slugs include
  `Grads-&-Apprenticeships-2027`, percent-escapes (`%2C`, `%28`), and an encoded
  non-breaking space (`%C2%A0`). It excludes `/`, so a path missing the id segment
  (`/BT/job/`) cannot match.

**Source and board.** `source = "successfactors"` (the adapter's `Provider()` — load-bearing
per atsboard AGENTS), `board = "jobs.bt.com"`, canonical `https://jobs.bt.com`. Every
posting link on the host maps to one board, which is correct: one sitemap lists all four
brands, and the adapter's hub support (per-posting tenant resolution via the URL's first
segment) already exists for exactly this multi-brand shape.

**Why no adapter change.** Verified live 2026-12-04: the sitemap lists ~150 postings; both
URL spellings return 200 with the JobPosting `itemtype`; `sfJobID`'s pattern (`/(\d+)(?:-[^/]*)?/?$`)
extracts `64390` from the locale-suffixed spelling and the full id from the bare one.
`sfCompany` resolves the employer through the entry's curated tenant map when the board is
added as a hub, which is an add-board configuration concern, not a recognizer one.

## Risks

- The slug regex is deliberately narrow; a posting shape the gate declines falls to manual
  review, never files a wrong board (fail-safe, per atsboard conventions).
- Host match is exact (`Hostname()`), so lookalike hosts cannot match.
