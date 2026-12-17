# Job boards behind a login, a paywall or a bot wall

This project does not crawl FlexJobs, Remote.co, DailyRemote, jobMaster, Trade Me Jobs, Jobr Kurwa,
Careerspace, hirehi.ru, hirify.me, Robert Half UAE, Mihnati, Totaljobs, CWJobs, Tanqeeb, Daijob,
Rust Jobs, Coroflot, NodeFlair, TokyoDev or Behance Jobs. Their postings sit behind an account, a paywall or a bot wall,
or they have no listing to walk; where the board is small, the employers' own boards are cheaper.

## Why this is out of scope

Checked live on 2026-12-17.

An account or a paid plan stands between a visitor and the posting:

- **FlexJobs**: a subscription board ($2.95 trial, then $23.95 per four weeks); employer names and
  details are for members. Its edge drops non-browser clients (HTTP/2 stream errors on `/` and
  `robots.txt`).
- **Remote.co**: same owner as FlexJobs. Its edge never answered a plain client or a headless
  browser; third-party write-ups report the employer name visible on 8 of 190 logged-out listings.
- **DailyRemote**: every sampled page is titled "<role> at [Hidden Company]", carries no
  JobPosting, and its Apply button leads to `/get-started` and `/sign_in`.
- **jobMaster** (Israel): the first page of each filter (16 cards) is public; page two and the
  unfiltered `/jobs/` redirect to the login page.
- **Trade Me Jobs** (New Zealand): the site answers 406 to plain clients, the API requires
  registered OAuth credentials (401), and the jobs sitemap lists 2,000 category pages. New Zealand
  is crawled through `seek`.
- **Jobr Kurwa**: a FlutterFlow app over Supabase; its public key reads no table, and listings come
  only from a per-user search call with a sending quota.
- **Careerspace**: `/jobs` shows eight personalised cards, posting pages carry no JobPosting and no
  employer link (applying goes through a `/redirect` that `robots.txt` disallows), and the site now
  sells a paid job-search service.
- **hirehi.ru**: about 80,000 pages with a JobPosting, but the way to apply is a recruiter's
  Telegram, email or LinkedIn contact sold on a paid plan; titles are rewritten.
- **hirify.me**: most postings hide the employer ("название доступно после авторизации") and
  the contact needs a login or the Plus plan.

No listing to walk:

- **Robert Half UAE**: `/ae/en/jobs` answers the home page, the UAE sitemap holds one URL, and
  `robots.txt` disallows `/ae/en/*`. Only some countries publish postings; Great Britain's job
  sitemap lists 527.
- **Mihnati** (Saudi Arabia, the Rozee.pk engine): posting pages carry a JobPosting, but the
  sitemap names only rozee.pk files (none of them Mihnati's) and the listing is an AJAX call behind
  reCAPTCHA.

A bot wall around a small board:

- **Totaljobs** and **CWJobs** (UK, StepStone group): even through the Scrapling tier with its
  proxy, Totaljobs answered a "Challenge Validation" page and CWJobs a 403, on two tries.
- **Tanqeeb**: an AWS load balancer answered 403 to every path except `robots.txt`, for plain
  clients and headless Chrome alike. It aggregates Gulf boards (Bayt, GulfTalent, Naukrigulf).
- **Daijob** (Japan): an AWS WAF challenge (202 with an empty body); its sitemaps list 157 English
  postings.
- **Rust Jobs**: a Vercel checkpoint (429) on every path; about ten live postings.
- **Coroflot**: a Cloudflare block page (not a challenge) for plain clients and headless Chrome.
- **NodeFlair** (Singapore): a Cloudflare challenge a headless browser did not pass in 15 seconds.
- **TokyoDev** (Japan): a Cloudflare challenge; about 135 postings, mostly on employers' Greenhouse,
  Lever or own career pages.
- **Behance Jobs**: a JavaScript cookie challenge (403) on `/joblist`.

The Scrapling browser tier could pass most of these walls, but each page costs a stealth Chromium
session on a crawl host that has no capacity to spare, for boards of a few hundred postings at
most.

Revisit if a board opens a keyless listing, or if the browser tier gains spare capacity: TokyoDev
first, read once to add its employers' ATS boards.

## Prior requests

- 2026-12-17: a 175-source job-search catalogue, checked source by source.
