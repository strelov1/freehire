# Freelance marketplaces and closed talent networks as sources

This project does not crawl Upwork, Toptal, We Are Rosie, Gun.io, Malt, Fiverr, Workana, Freelancer,
PeoplePerHour, Topcoder, Lemon.io, A.Team, Contra, CloudDevs or Turing. It reads job boards and ATS
platforms that publish vacancies. A freelance marketplace that publishes a public, keyless listing of
roles with a named client and a page per posting is crawled as an ordinary source: Hubstaff Talent is.

## Why this is out of scope

Checked live on 2026-11-18:

- **Upwork**: the job search and the old `/ab/feed/jobs/rss` feed both answer a Cloudflare block
  page (HTTP 403) to a plain client. What it lists are one-off gigs and hourly contracts, not
  vacancies.
- **Toptal**: `/freelance-jobs` and `/sitemap.xml` answer the same Cloudflare 403. Toptal is a
  closed talent network: its engagements are matched to vetted members, not published.
- **We Are Rosie**: the site has no public listing at all (`/jobs` is a 404); gigs are offered to
  members inside the product.
- **Gun.io**: `gun.io/jobs/` (WordPress) shows four rotating teaser cards ("A Series B SaaS
  company…") with no id, no company and no per-job page; every link goes to the sign-up flow on
  `app.gun.io`, where the real listing sits behind a login. The sitemaps and `wp-json` carry no job
  type.

Checked live on 2026-12-17:

- **Malt, Fiverr, Workana**: every page, including `robots.txt` on Malt, answers a Cloudflare
  challenge (403) from a residential address and from the crawl host. Fiverr lists sellers' services,
  not roles.
- **Freelancer**: the keyless `/api/projects/0.1/projects/active/` answers, but even with
  `full_time_projects=true` it returns one-off gigs ("Fix ChatGPT Plus Subscription") with no named
  buyer (`owner_id` null), 4,458 of them.
- **PeoplePerHour**: `/freelance-jobs` answers 202 with an empty body; the sitemaps list freelancer
  profiles and certificates.
- **Topcoder**: the public API (`api.topcoder.com/v6/challenges`) returns prize challenges, not roles.
- **Lemon.io, A.Team, Contra**: closed networks. Lemon.io's `vacancy` and `job_landing` sitemaps hold
  no URL, A.Team's sitemap has talent and case-study pages only, Contra's `/opportunities` carries no
  posting and its sitemap only blog and hire pages.
- **CloudDevs**: its `job_listing` sitemap names 780 `/job/` pages, but they are third-party postings
  republished as lead generation (duplicate slugs such as `…-contractor-4`), with no JobPosting and
  no employer apply link.
- **Turing**: `/jobs` redirects to `work.turing.com/jobs`, a client-rendered page with no job data;
  the only job-like sitemap entries are job-description templates. Roles go to vetted members.

A browser tier could pass Cloudflare, but each page costs a stealth Chromium session (see the
Scrapling tier in `internal/ingest/sources/AGENTS.md`), and what is behind the wall is not a
vacancy catalogue.

Revisit if one of them publishes a public, keyless listing of employment roles (a feed, an API or
server-rendered pages a plain client is served).

## Prior requests

- 2026-11-18: a "20 websites to find a remote job" list, checked board by board.
- 2026-12-17: a 175-source job-search catalogue, checked source by source.
