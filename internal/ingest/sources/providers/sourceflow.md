**SourceFlow note** (`sourceflow`): SourceFlow is a UK website platform for recruitment agencies,
not an ATS — the agency's CRM (often Bullhorn) feeds it. Every site serves the same keyless
endpoint its JobsFeed component calls, `POST https://<host>/_sf/api/v1/jobs/search.json` with
`{"job_search":{"query":"","location":{},"filters":{},"commute_filter":{},"offset":N,"jobs_per_page":50}}`
(verified live 2026-12-08 on kodastaff.com, xcede.com, vetrorecruitment.co.uk, hero.ie,
maxwellbond.co.uk). The board is the site's host, spelled as the site serves it (`www.` included).

- A page holds at most 50 rows whatever `jobs_per_page` asks (100/500/1000 all answered 50);
  `offset` walks it, `total_size` is the catalogue size. A walk that ends short of
  `total_size` fails rather than letting the sweep close the unread rest.
- Rows carry the full HTML `description`; there is no detail call.
- An emptied listing answers `{"total_size":0,"results":[]}` (measured with a query matching
  nothing); a host that is not SourceFlow answers 405 HTML. `results` absent fails the crawl.
- A posting's page is `/jobs/<url_slug>`; `/job/<slug>` is a 404 on every site checked. The
  slug's shape is per-site (`14962-project-scheduler-remote`, `teaching-assistant-primary-15695`),
  so the stable id is the row's UUID `id`, not `external_reference`.
- `categories` are each site's own facets; only "Work Arrangement" (On Site/Hybrid/Remote) and
  "Employment Type" are read. "Permanent" states tenure, not hours, and maps to nothing.
- Postings are the agency's vacancies for clients it does not name; Company is the agency.
- `salary_package` is free text ("£95 - Per Day", "110000") and `salary_low/high` were 0 on
  every row seen, so no structured salary is set.
- Some sites answered no JSON (acre.com, caminosearch.com, sgi-recruitment.com, earthstream.com):
  they are on another platform or a different SourceFlow build; check a host by the endpoint
  before adding it.
