# curately

Curately (www.curately.ai) customers run a career board on `<board>.curately.ai`; the board is
that subdomain label. Read live on 2026-12-28.

- **The listing is the board's sitemap.** `/sitemap.xml` names every open posting
  (`/jobs/<id>-<slug>/apply`) and the board's own root, and nothing else; any other address fails
  the crawl, since a moved posting would otherwise close. An unknown subdomain does not resolve,
  and a host without a board answers 404.
- **The sitemap is a cached copy that lags the home page by hours.** On 2026-12-28 a posting
  made at 16:10 UTC was on the home page and not in the sitemap at 21:35, and was in it by
  23:52. So a new posting arrives late; nothing closes early, since a posting closes only after
  48 hours unseen. By 00:00 the next day all seven boards' counts matched their home pages. The
  home page is not the listing instead: it links 20 postings of a longer board.
- **An empty board needs two answers.** Its sitemap names only the root, and its home page says
  "All jobs · 0". How a failing backend answers was never seen, so a root-only sitemap alone
  closes nothing.
- **A posting page is server-rendered with a `JobPosting` ld+json.** `hiringOrganization` is the
  client the job is at (each AgileOne board is one client), not the staffing firm. A removed
  posting answers 404; a wrong slug redirects to the canonical address.
- **`validThrough` is no deadline.** It lies in the past on postings that still take
  applications.
- **Work mode is only in the page's badge** (`On-site`, `Hybrid`, `Remote`). Remote postings also
  state `TELECOMMUTE`, and most of them carry no `jobLocation`.
- **`employmentType` states `CONTRACTOR` beside `FULL_TIME`, one of the two, or nothing.** The
  contract wins: these are contingent assignments.
- **The ids in posting addresses are small per-board numbers**; `external_id` is namespaced by
  board, so they cannot collide.
- **Not in `atsboard`, and not harvested.** Only the boards the owner approved are crawled
  (seven AgileOne client boards), so a submitted link must not add a board by itself. Do not add
  another board without the owner's approval.
