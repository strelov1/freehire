# Worker commands: events, certifications and courses

Part of the [worker index](../workers.md): what each `cmd/<name>` worker does, when it runs, what it needs, and the trap behind it. The public listings that are not job postings.

- `ingest-events` — crawls tech events (hackathons, conferences, CTFs, programming contests)
  into the `events` table, separate from the job crawl and its `boards` catalogue: the source
  list is code (`events.All` in `internal/ingest/events`), about fifty requests a run. Run it
  on a timer every 6–12 h. A failing source is skipped and its listing kept (nothing of it is
  closed as unseen), and the run exits 1 after writing the rest. `-dry-run` fetches every
  source and prints counts without a database; `-source devpost` crawls one. Ended events
  close by date and the same event on two platforms is folded at the end of each run. The
  Devpost, Devfolio and MLH reads are undocumented endpoints: a source that starts returning
  zero events has changed shape, so check its adapter against a live response.
- `ingest-certifications` — fills the `certifications` table from the list in the repository
  and the Microsoft Learn catalog, then counts the open postings that name each one with the
  site's own search. Run it daily on a host that reaches search (`MEILI_URL`). About a hundred
  and fifty requests to learn.microsoft.com. A source that fails, returns nothing or returns
  under half of what is open closes nothing, and the run exits 1 after writing the rest.
  `-dry-run` needs neither database nor search; `-source curated` reads one.
- `ingest-courses` — crawls online courses (`courses.All` in `internal/ingest/courses`) into
  the `courses` table. Once a day: about sixty requests, thirty thousand rows, several
  minutes, most of them waiting on the catalogues. A source that errors, answers nothing or
  answers under half of its open courses has nothing closed, and the run exits 1 after
  writing the rest. `-dry-run` prints per-source counts without a database; `-source
  coursera` crawls one.
