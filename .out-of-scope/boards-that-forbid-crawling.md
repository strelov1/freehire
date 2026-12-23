# Job boards whose robots.txt or terms forbid crawling

This project does not crawl FINN jobb, StepStone, Hays, Michael Page, Akhtaboot, GaijinPot Jobs,
Eluta or Jora. Each one's `robots.txt` or terms of use forbid a general crawler, so they need the
owner's permission or a partner feed.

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
- **Akhtaboot** (Jordan, Gulf): `robots.txt` ends with `User-agent: *` / `Disallow: /` and admits
  only named search and aggregator bots. The board lists 74 postings, 5 of them in the UAE.
- **GaijinPot Jobs** (Japan): `robots.txt` is `User-agent: *` / `Disallow: /` with an allow-list of
  named search bots; plain clients also get an Akamai "Access Denied".
- **Eluta** (Canada): `robots.txt` disallows `/search/`, `/rss?` and `/cache/`, the whole listing
  surface, for every agent. It is a meta-search over Canadian employer career sites; Canada
  reaches the catalogue through `jobbankca` and the ATS adapters.
- **Jora** (SEEK): `robots.txt` disallows `/job/`, `/job-search/`, `/view-job/`, `/rss` and, for
  agents it does not list, `/`; every page also answers a Cloudflare challenge. Its SEEK share is
  crawled through `seek`; the rest comes from employer career sites.

Revisit if an owner grants written permission or offers a partner feed. FINN is the one worth
asking: it is the largest Norwegian board, and no Norwegian board is crawled here. NAV's job feed
(`pam-stilling-feed.nav.no`, a JSON feed read with a public token that NAV publishes) is a
permitted way to reach Norwegian postings without FINN.

## Prior requests

- 2026-12-17: a 175-source job-search catalogue, checked source by source.
- #5707: the Michael Page adapter.
