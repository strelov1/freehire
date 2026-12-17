# Job boards that no longer publish postings

This project does not crawl Pangian, Remote4Me, Germany Startup Jobs, Hired, Krop, Laimoon,
RemotePython or AI Jobs (aijobs.net). None of them publishes postings any more.

## Why this is out of scope

Checked live on 2026-11-18:

- **Pangian**: every pangian.com address, including the old listing (`/job-travel-remote/`) and
  `/feed/`, answers a 114-byte parking page that redirects to `/lander`.
- **Remote4Me**: the home page is a static landing page ("1000+ remote jobs from 20+ job boards")
  whose 90 job-area links all open one Google Form; `/faq` and `/about` redirect to it, `/rss` and
  `/sitemap.xml` are gone, and the only JSON-LD is the site's own Organization markup. Even when
  live it republished other remote boards, most of which are crawled here directly.

Checked live on 2026-12-17:

- **Germany Startup Jobs**: germanystartupjobs.com (and `www.`) redirects to tech-summit.org, an
  unrelated conference site; `/jobs` and `robots.txt` are 404. Berlin Startup Jobs is a separate
  site.
- **Hired**: hired.com redirects to a page about LHH's history; Hired was folded into LHH (Adecco)
  in June 2024. Even when live it was an inverse marketplace: companies approached vetted
  candidates, and no vacancy was public.
- **Krop**: `/jobs`, `/creative-jobs` and `/jobs/rss` all answer the home page of a portfolio
  builder, byte for byte; `/post-a-job` is 404 and the sitemaps list pages and portfolios only.
- **Laimoon**: the site is now a course marketplace. Every jobs path (`/uae/jobs`, `/jobs`,
  `/career`) and `robots.txt` redirect to courses.laimoon.com, a host with no DNS record.
- **RemotePython**: the board and its RSS feed list two postings, from 2026-09-18 and 2026-10-31,
  with no JobPosting markup. Python roles reach the catalogue through the general sources.
- **AI Jobs**: aijobs.net and ai-jobs.net redirect to foorilla.com, which answers a JavaScript
  cookie challenge to a plain client (`robots.txt` and the sitemap too) and shows anonymous
  visitors about two pages of postings before asking them to sign in. The `aijobs` board was
  retired on 2026-09-07.

Revisit if one of these sites serves its own job postings again.

## Prior requests

- 2026-11-18: a "20 websites to find a remote job" list, checked board by board.
- 2026-12-17: a 175-source job-search catalogue, checked source by source.
