# Job boards whose robots.txt or terms forbid crawling

This project does not crawl SEEK, JobStreet, JobsDB, FINN jobb, StepStone, Hays, Michael Page,
Idealist, Akhtaboot, GaijinPot Jobs, Eluta or Jora. Each one's `robots.txt` or terms of use forbid a
general crawler, so they need the owner's permission or a partner feed.

## Why this is out of scope

Checked live on 2026-12-17:

- **FINN jobb** (finn.no, Norway): technically easy. An Atom feed of 2,000 newest ads (about 800 a
  day) and ad pages with a JobPosting, no challenge. But `robots.txt` says "Crawling FINN.no is
  prohibited unless you have written permission", and the terms forbid robots and spiders without
  consent.
- **StepStone** (Germany): listing pages (25 postings each) and posting pages with a JobPosting are
  reachable through the Scrapling tier. But `robots.txt` disallows `/public-api/` and `/jobs/*?*`,
  which covers every listing page after the first, and the terms of use (clause 4.3.4, version of
  2025-11-06) prohibit scraping.
- **Hays** (recruitment agency): the country sites' job sitemaps (UK 5,811, France 2,410, Belgium
  693, Ireland 486) and posting pages with a JobPosting answer a plain client, but the terms of
  hays.co.uk and hays.ie state "No framing, harvesting, 'scraping' or other manipulation of the
  content of the Site is permitted."
- **Michael Page** (recruitment agency): every country site is one engine that answers a plain
  client, and `robots.txt` leaves `/jobs` and `/job-detail/` open. But the terms (michaelpage.com.au,
  read on 2026-12-23) allow the content only "for non-commercial or personal use" and forbid to
  "reproduce, adapt, store, transmit, print, display, commercialise, publish" it otherwise. An
  adapter was merged on 2026-12-19 (#5707) and removed before any board was added.
- **Idealist** (idealist.org, nonprofit jobs): technically easy. `robots.txt` leaves the postings
  open, and the sitemap named about 2,070 English ones on 2026-12-21. But the terms (updated on
  2026-06-15, read on 2026-12-23) ban "spiders, robots, scrapers, crawlers" in clause 3.d(j), and in
  3.d(k) forbid to "scrape, copy, republish, license or sell the data".
- **Akhtaboot** (Jordan, Gulf): `robots.txt` ends with `User-agent: *` / `Disallow: /` and admits
  only named search and aggregator bots. The board lists 74 postings, 5 of them in the UAE.
- **GaijinPot Jobs** (Japan): `robots.txt` is `User-agent: *` / `Disallow: /` with an allow-list of
  named search bots; plain clients also get an Akamai "Access Denied".
- **Eluta** (Canada): `robots.txt` disallows `/search/`, `/rss?` and `/cache/`, the whole listing
  surface, for every agent. It is a meta-search over Canadian employer career sites; Canada
  reaches the catalogue through `jobbankca` and the ATS adapters.
- **Jora** (SEEK): `robots.txt` disallows `/job/`, `/job-search/`, `/view-job/`, `/rss` and, for
  agents it does not list, `/`; every page also answers a Cloudflare challenge. Its SEEK share is
  out for the reason below; the rest comes from employer career sites.
- **SEEK** (Australia, New Zealand), **JobStreet** (Singapore, Malaysia, Indonesia, the Philippines)
  and **JobsDB** (Hong Kong, Thailand): one platform. `robots.txt` on all eight sites disallows `*?`,
  `/graphql` and `/api/jobsearch/` for agents it does not name, which is every address the listings
  and descriptions come from, and six of them disallow the posting pages (`*/job/`) too (read on
  2026-12-23). They were crawled until that day, when their boards were retired and their postings
  closed; by then the sites answered the crawler with a Cloudflare block, JobStreet and JobsDB since
  November and SEEK since mid-December.

Revisit if an owner grants written permission or offers a partner feed. FINN is the one worth
asking: it is the largest Norwegian board, and no Norwegian board is crawled here. NAV's job feed
(`pam-stilling-feed.nav.no`, a JSON feed read with a public token that NAV publishes) is a
permitted way to reach Norwegian postings without FINN.

## Prior requests

- 2026-12-17: a 175-source job-search catalogue, checked source by source.
- #5707: the Michael Page adapter.
- The `seek` and `jobstreet` adapters, removed in December 2026; the code is in git history.
- 2026-12-21: the job providers in Firecrawl Alexandria's job-postings benchmark, checked one by one.
