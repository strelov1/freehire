**WantApply traps** (`wantapply`):

- **It is a partner feed, not a scrape.** WantApply asked freehire to stop crawling its sites, because the crawl distorted its visitor statistics, and issued a key instead. Never go back to `wantapply.com/api/jobs` or `wantapply.cy`, not even as a fallback when the feed is down.
- **One feed covers both sites.** On 2026-12-23 all 323 of its postings in Cyprus were the open postings of the former `wantapply-cy` source, which is why that adapter is gone.
- **The key (`WANTAPPLY_API_KEY`) goes only in the `x-api-key` header** and expires: the docs say after 180 days, WantApply said a month for the first one. An expired key answers 401, `board_health` shows it, and every posting closes within the hour (below). Ask WantApply for a new key.
- **Full descriptions are not allowed.** The feed gives a plain-text `summary` of at most ~300 characters, and its terms ask partners to delete stored full descriptions. A posting without a summary gets a one-line pointer to WantApply, because an empty body would make the pipeline keep the stored one (`StoredBodyLookup`).
- **Apply opens the exact `wantapplyUrl`**, so the source is in `outboundurl`'s `untaggedProviders` and carries no `utm_source`.
- **Postings may be shown for at most an hour after the last successful refresh** (`MaxUnseen`): `cmd/ingest` closes them even after a failed run, and the next good run reopens them. Three failed runs in a row also cool the only board for 6 hours, so an outage of an hour hides the source until that ends or its `board_health` cooldown is cleared.
- **A refresh may start at most once in 15 minutes**, a failed one included. Keep `ingest_schedule.cadence_sec` at 1200: under 900 breaks the feed's limit, and 3600 leaves no spare run inside the hour.
- **The posting id is the page slug, not the feed's `id`**, so postings crawled before the feed keep their rows and public URLs.
- **`salaryMin`/`salaryMax` are almost never set**; the free-text `salary` (about 8% of postings) goes into the body.
