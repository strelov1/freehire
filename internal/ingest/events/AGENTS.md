# internal/ingest/events

Tech events (hackathons, conferences, CTFs, programming contests) crawled from public event
platforms into the `events` table (migration 0340) by `cmd/ingest-events`, served by
`/api/v1/events` (`typespec/events.tsp`, `internal/api/handler/events.go`) and the `/events`
pages.

## Always true

- **Not a job source.** Nothing here touches `jobs`, `boards`, the pipeline or Meilisearch. An
  event has dates, a format and prizes, not a company or an apply method. The source list is
  code (`All`), not catalogue rows.
- **Dedup key within a source** is `(source, external_id)`. A source that lists one conference
  under several topics (confs.tech) folds them into one event with every topic as a theme.
- **Across sources** an event is folded at read time: `LinkDuplicateEvents` points
  `duplicate_of` at the row with the same `norm_title` and kind, starting within three days,
  from the source with the lowest `Rank`. Lists and the sitemap show canonical rows only; a
  folded row's page still answers. Give a richer source (prizes, deadlines) the lower rank.
- **Closing:** `CloseEndedEvents` closes by date (a day after the end, or the start when there
  is no end). `CloseUnseenEvents` closes a source's events unseen for three days, and only runs
  for a source whose fetch succeeded, so an outage never empties a listing. A fetch that
  returns no events counts as failed for the same reason. A re-sighting reopens. Run skips events already over, so whole-year sources do not churn.
- **Geography is dictionary-only**, like jobs: `Place` and `Country` go through
  `internal/dict/location`; an unresolved country stays `""`.
- **Personal data:** Devfolio returns participants' profiles with each hackathon. Never map them.

## Sources

| Provider | Endpoint | Notes |
|---|---|---|
| `devpost` | `devpost.com/api/hackathons` | Undocumented JSON, nine per page; dates are a display string (`parseDevpostPeriod`); invite-only dropped |
| `mlh` | `www.mlh.com/seasons/<year>/events` | JSON blob in the page; this year's and next year's season |
| `devfolio` | `api.devfolio.co/api/hackathons` | Undocumented JSON; applications open |
| `confstech` | GitHub `tech-conferences/conference-data` | One file per year and topic; a missing file is a 404, skipped |
| `developers-events` | `developers.events/all-events.json` | ~4 MB, every edition since 2017; only `status: open` |
| `ctftime` | `ctftime.org/api/v1/events/` | Crawl-delay 10 s: one request per run |
| `codeforces` | `codeforces.com/api/contest.list` | Official API; rounds not started |

Adding one: an adapter returning `[]Event`, a line in `All`, a fixture in `testdata/` cut from
a real response, and a test. Check `-dry-run -source <name>` against the live endpoint.
