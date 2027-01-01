# Notifications: matching saved searches

Part of the [notifications](../notifications.md) conventions, the bullets of its "Always true" list about how `notify` matches saved searches to new jobs: one search per distinct query, only when a digest could go out, and the per-subscriber skill-match and avoid-skills filters applied after it.

- **Matching is O(distinct queries), not O(subscribers).** `notify.Runner.Run` groups
  subscriptions sharing a saved-search query so the search index is hit once regardless of
  how many people subscribed to it. A per-subscription loop would multiply index load by
  subscriber count.
- **A query is searched only when its digest could go out** (`notify.searchDue`). Grouping
  buys little in practice — measured 2026-11-05, 2,451 active subscriptions carried 2,332
  distinct queries — so the real cost was the cadence: every five-minute pass ran all
  ~2,100 of them while an hourly digest can use one search an hour, and Meilisearch was
  the busiest process on the host (~4 cores, ~530 MB/s read). A person's subscriptions
  (user and channel; a webhook alone) are searched together: `instant` every pass;
  `interval` once the interval since the last message has elapsed, outside quiet hours,
  and then once per interval while nothing is found; `daily` when `DigestDue` says the
  day's digest is due, hourly while it stays due. The result is that a posting is found
  no later than one interval after it appears and sent in that same pass — the latency
  the interval already promised. `subscriptions.last_searched_at` (migration 0239) holds
  when a subscription was last searched, stamped with the pass's START, and a search
  after a gap **pages back** to it (less `matchLag`, an hour, for the drain's indexing
  delay; at most `maxMatchHits`), so the gap loses nothing a five-minute scan would
  have recorded; what the last page holds beyond that point is not recorded. A
  never-searched subscription is always due and reads one page. The
  run log's `skipped_queries` and `searches` (index requests, counting pages) are what
  measure it. **Carry-over sends are the one seam**: a message released earlier (a
  failed send, a relinked chat) can go out on a pass that did not search, and what was
  indexed since the last search then waits for the next due pass.
- **A searched subscription does not record a posting created more than `maxMatchAge`
  (7 days) before its previous search**; a match already recorded is sent as before. The first page has no other age limit, so a dictionary fix
  that gave old postings a new level or category would mail them as new: on 2027-01-01 such a
  backfill stood to reach 777 active alerts. A never-searched subscription is bounded by
  `start_at` alone. The price: a posting that becomes findable only after a search made more
  than 7 days past its `created_at` (restored, released when a duplicate's owner closed,
  reopened, or given a field by late enrichment) is not announced, and a company newly added to a watchlist, or an
  edited query, reaches back 7 days rather than to `start_at`.
- **Nothing is sent until the pass has matched every due query, so matching speed is when
  digests arrive.** One query at a time, the 3,600 daily searches India is due at 09:00
  took hours (2026-12-26), and every other subscriber waited behind them. So `matchWorkers`
  queries run at once, a query that pages back asks for `matchPageSize` hits after its first
  page, and a request names the document fields matching reads (`matchAttributes`): 200 of
  those subscriptions took 31 s. A field missing from that list reads as empty, without an
  error, so whatever `recordHits` starts to read must be added to it.
- **A posting is matched only when it holds every word of the query** (`SearchParams.AllWords`).
  Without it Meilisearch drops words from the end once the full matches run out, newest first
  within each step, so "account manager berlin" also recorded every new account manager
  elsewhere: in 42 of 111 such searches more than half of the recorded postings lacked a word
  (2026-12-26). The price is that a long list of words may find nothing at all: 12 of the 129
  searches of several words. The site's search still lists the looser postings below the full
  matches, so its total can be larger than what a digest finds.
- **A saved search's minimum skill match is applied per subscriber, after the search.**
  `min_skill_match` is a web filter the search never reads: the percent depends on the reader, so
  `Runner.match` computes it per (hit, subscription) pair against the subscriber's live
  `user_profiles.skills`, with the same formula as the job list (`computeClientMatch`). It can
  only thin the pages the search read: on a broad query, jobs clearing the threshold but beyond
  those pages are not reached. A query carrying only this param does not narrow the catalogue, so
  a subscription to it is refused like any other unfiltered search (`search.Narrows`).
- **Avoid-skills is enforced as a per-subscriber post-filter, not folded into the shared search.**
  `Runner.match` batch-fetches every active subscriber's live `user_profiles.excluded_skills` once
  per pass (`Store.ListUserProfileSkillSets`) and `matchQuery` skips a `(hit, subscription)`
  pair whose job carries a skill that subscriber currently avoids — evaluated against the *live*
  preference, not whatever `skills_exclude` (if any) got frozen into the saved search's own query
  string at creation time. Do not move this into the Meilisearch `Filter`: that would make the
  filter subscriber-specific and defeat the canonical-query grouping above, turning matching back
  into O(subscribers).
