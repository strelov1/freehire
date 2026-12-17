# Visa-sponsor registers as sources

This project does not ingest MyVisaJobs or the UK register of licensed sponsors as job sources.
They list employers that sponsor visas, not open vacancies.

## Why this is out of scope

Checked live on 2026-12-17:

- **UK register of licensed sponsors (workers)**: gov.uk publishes it as a dated CSV of about
  10.9 MB with the columns `Organisation Name, Town/City, County, Type & Rating, Route`. A row
  names a licensed employer and the visa route it may sponsor; it has no role, date or link.
- **MyVisaJobs**: its pages are built from the US Department of Labor's LCA and PERM disclosure
  data. A company card's "Jobs Offered" (for example 12,837) counts past H-1B and green-card
  filings, not open roles. Employer-posted jobs exist only behind an account, and the H-1B search
  answers a Cloudflare challenge.

A sponsor signal on postings ("this employer sponsors visas") would be a feature of its own: match
the employer to the UK register's Skilled Worker route, or to the DOL LCA disclosure files directly
rather than to MyVisaJobs.

Revisit if a visa-sponsorship facet is planned; these registers then become a company-level data
source, not a job source.

## Prior requests

- 2026-12-17: a 175-source job-search catalogue, checked source by source.
