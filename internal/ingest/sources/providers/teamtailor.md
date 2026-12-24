**Teamtailor traps** (`teamtailor`):

- **The listing walk is hand-rolled and earns `fullBoardListing`.** It retries `/jobs`→root on a 404 and then follows the path it landed on. A later-page failure, or reaching its page cap without a genuinely empty page, fails `Fetch`; the empty-page proof is the RAW per-page item count, read before cross-page dedup.
- **An employer's own page may ignore `?page=N`.** Such a site repeats page 1, which never proves the board's end, so after the third repeat the board is read from `jobs.rss` instead (`feedJobs`). The feed carries each posting whole, and that is needed too: on 2026-12-24, five of six such sites linked an application form or a page without a `JobPosting`, so reading their job pages gave an empty board without an error. The feed is trusted only when it reaches its empty end and names every posting the page does; otherwise the repeated-page failure stands. Keep such a board catalogued under its teamtailor.com host when the custom domain serves no feed: the site names that host nowhere (issue #5678).
- **A repeated page is often a board that moved.** A renamed career site 301s to its new host and drops the query, from the listing and from the feed alike, so the crawl fails with the same error. Follow the redirect by hand and add the new host as a board. Getro venture-portfolio sites catalogued here fail the same way and are not Teamtailor at all.
- **The page cap once truncated a live board.** A probe against real prod boards found `ttMaxPages=100` silently truncating a real one — `tantor.teamtailor.com` (2000 open postings in the catalogue) still returned full listing pages at 100 and 101, with its true end only past page 120, a confirmed ~20-25% under-collection on a live board — closed by raising the cap to 1000 (`openspec/changes/archive/2026-11-25-teamtailor-listing-cap-fix`).

- **The shared media CDN is not an employer board.** On 2026-11-16,
  `careers.team.blue` embedded `media.cdn.teamtailor.com/images/s3/...` in CSS
  background images. URL recognition declines that exact host, including asset paths;
  a tenant merely named `media` on the normal career-host shape remains recognisable.
