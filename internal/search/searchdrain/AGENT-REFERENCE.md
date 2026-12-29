# Facet-search drain conventions

## Scope
Incremental facet-search indexing via the `search_outbox` queue, mirroring `internal/ai/embed`/`semantic_outbox`. Since 2026-11-05 this queue is the ONLY routine path to the live index: the full `reindex` no longer runs on a timer, only by hand after a backfill that writes around the queue.

## Every document change must reach this queue
A change that moves a search document without queuing its job waits for a rebuild that no longer comes. The writers that queue:
- ingest, tg-extract, hydrate-adzuna, employer/moderation writes — `EnqueueSearchOutbox` in the write's transaction;
- enrichment (`cmd/enrich`'s `Complete`) — the `enrichment.*` facets;
- `cmd/import-collections` (collection tags) and `cmd/backfill-derive` with `BACKFILL_DERIVE_SEARCH=1` (facets);
- a DUPLICATE's change (joins/leaves a cluster, closes/reopens, geography moves) queues its canonical ROOT — the `jobs_enqueue_duplicate_owner` triggers (migration 0240), since the owner's document carries the closure geography and the cluster counts;
- a copy that takes over its group when the original closes — `cmd/promote-copies`;
- a posting re-seen after search withheld it as unseen — `RefreshUnchangedJob`/`TouchJob` (`withheld_if_seen_before`);
- time alone (a job reaches `jobreality.OldAgeDays`, or its source's unseen window runs out) — `EnqueueSearchAgeCrossings` and `EnqueueSearchUnseenCrossings` (the latter in job_activity chunks), run by `cmd/reindex`'s marker-only mode with its cursor in `marker_pass_cursors`.

The end of the fresh window (`jobreality.StaleAgeDays`) deliberately does not come through here: every posting reaches it and only `reality.class` changes, so the marker-only run edits it in both engines by filter (`search.ExpireFresh`, `search.FreshExpiry`). Queued, it was up to half a million documents a day.
A job the drain finds withheld (`search.Withheld`) but still indexed is marked closed by the drain itself (`CloseJobs` in `searchIndexer.IndexBatch`), not routed through `search_delete_outbox` — that queue treats an open canonical job as reopened and requeues it here, a loop. Marked, not deleted: a deletion task costs minutes on this index whatever it is given (2-15 min at the end of 15 production waves on 2026-12-23, for 1 to 3,587 documents), while marking 2,001-8,000 documents took a median of 23 s. A posting that becomes listable again is replaced whole, which clears the marker.
View counts are the one sortable field that does NOT come through here: `cmd/rollup-views` writes `view_count` straight into existing documents (`search.SetViewCounts`). Queuing them re-built ~1.7M whole documents a day and kept the queue from ever emptying (2026-11-14), which left real changes to older postings waiting for days. It writes only a job whose count crossed into a new step (`viewStep` in `cmd/rollup-views/index.go`: nothing under 5, then every 25%): writing all ~2.5M jobs viewed a day kept Meilisearch busy for hours and the run going a whole day (2026-11-17). The drain's own rewrites carry the exact `jobs.view_count`. The write is a partial update with `skipCreation` in tasks of 50k (`viewCountChunk`), not edit-by-function: every task pays ~40 s of fixed index post-processing, and 2k-document edit tasks kept the engine busy 5.3 h a day (2026-11-22).
What stays rebuild-only: a backfill that writes without queuing (`docs/agents/workers/`), and a settings change that needs re-indexed data.

## Always true
- Work flows through `search_outbox` — a reference-only queue (`job_id` + lease/retry, not a copy of the job or a target-version/target-model column: the facet index has no staleness key beyond `content_hash`, which `cmd/ingest`'s cheap-write gate already checks before enqueuing).
- `cmd/ingest` enqueues (`EnqueueSearchOutbox`, `ON CONFLICT (job_id) DO NOTHING`) inside the SAME transaction as the job's upsert and the enrichment enqueue — atomic with the write, not best-effort after it.
- `DO NOTHING` leaves an entry that a wave holds as it is, too. So a wave's end (`CompleteSearchOutbox`) compares each job's `updated_at` with the one the wave read, deletes the entry of an unchanged job only, and frees the others for the next claim. A write that changes a document must therefore stamp `updated_at`, or re-stamp the entry with a new id (`RequeueSearchOutbox`).
- The enqueue is unconditional: it does not check `MEILI_MASTER_KEY`. `cmd/search-drain` is the sole gate on whether indexing is actually configured; an unconfigured deployment just never drains the queue.
- `ClaimSearchOutboxBatch` joins `jobs` and filters `closed_at IS NULL AND duplicate_of IS NULL` at claim time (not just enqueue time) — a job that closed or became a non-canonical repost between queueing and draining is simply never claimed. That entry no longer sits in the table forever: `cmd/reindex` purges stale rows after a successful facet swap (`DeleteSearchOutboxCreatedBefore`, gated on `o.created_at < startedAt AND j.updated_at < startedAt` so an entry whose job changed again during the run survives for the next drain).
- One wave (`SEARCH_DRAIN_BATCH_SIZE`, default 2500) is built and handed over as ONE `IndexJobs` call, and completed only once the engine is through with it (unlike `internal/ingest/linkimport`'s `SubmitJobs`: a silently-dropped push here would leave the outbox entry deleted with nothing actually indexed). On a batch-level failure the runner retries the wave as two halves, recursively, down to single entries (`run.split`), so one poison/corrupted/deleted row can't sink the wave and a wave the index rejects whole (Meilisearch's 100 MB payload limit, HTTP 413) costs a split or two instead of one push per document — with four exceptions that leave the wave claimed for its lease to retry whole:
  - **the call context ended** (`run.skipOnContextEnd`) — its own `CallTimeout` fired, or the run is being cancelled. See the incident note below for the timeout half; the cancellation half is why the guard reads the CONTEXT rather than the error. `freehire-reindexw` stops this service before every rebuild, so an ordinary SIGTERM used to drive the whole wave through the per-item path, and `Fail` writes on a background context — three such stops dead-lettered an entry the enqueue's `ON CONFLICT DO NOTHING` then never re-added.
  - **the Indexer could not assemble the wave's documents** (`ErrSkipWave`) — `cmd/search-drain` could not read duplicate geography, form questions or campaigns. A damaged row (XX001) of the first two never heals, so the wave is split and only the job using it stays claimed (`ErrSplitWave`). A push always carries `countries`/`regions`/`cities`, so one built without the union OVERWRITES the widened geography of a multi-city role; per-item pushes would too.
  - **Meilisearch is unreachable** (`search.IsUnavailable`: a communication or timeout error, exhausted retries, or a 408/502/503/504) — an outage is not the entries' fault. Charging it per entry dead-lettered every queued job in three runs (3-6 minutes at the 1-2 minute cadence), and nothing re-queues a dead letter. The removal runner applies the same rule, and for it the stake is higher: a dead-lettered removal leaves a private or deleted job publicly searchable, with no job row left to touch. It is classified in the runner, so every Indexer and Deleter adapter is covered. A per-document rejection (`task N failed`, a 400, a 413 payload) is not unavailability and still splits and charges. An engine that stays down leaves entries claimed and re-leased indefinitely instead of dead-lettered; the queue depth and age are what show it.
  - **`Complete` failed after the push succeeded** — the documents are already in the index and completing them cannot fail over a single row's content, so a per-row fallback would only re-push every document. The re-push a later run makes is idempotent.
- **The 90-180s per-push figure below is from 2026-08-05 and no longer matches production.** Re-measured 2026-08-18 over 449 drain batches of 200 documents in two hours: **mean 7.69s, min 2.32s, max 21.24s**. The index had shrunk to ~1.47M documents by then. Treat the paragraph below as the worst case it was written from rather than the current cost — but **do not retune `SEARCH_DRAIN_CALL_TIMEOUT_SECONDS` on this measurement alone**: the 600s default and `skipOnContextEnd` exist because misclassifying a slow-but-successful push as failed produced a real outage, and a generous timeout costs nothing when pushes are fast.
- **`SEARCH_DRAIN_CALL_TIMEOUT_SECONDS` must stay generous (600s default) and must never drop back near the observed per-push cost.** A push to this index costs 90-180s+, dominated by Meilisearch's whole-index re-merge, almost independent of batch size — a single document costs about as much as a 500-document batch. If the timeout is too tight, a normal successful-but-slow batch gets misclassified as failed; falling back to per-item in that case would turn ONE slow-but-fine batch into up to `BatchSize` equally slow individual pushes, all competing for the same disk IO that starves `freehire-web`'s `accept()` queue — this is not hypothetical, it produced a real ~8-minute outage plus a second unattended multi-hour recurrence on 2026-08-05, the first day this worker ran in prod. `run.skipOnContextEnd` is the fix: it distinguishes "the call context ended" (skip the wave, no fallback) from "Meilisearch reported a real per-document error" (fall back, since that assumption — isolate one poison row from N-1 healthy ones — still holds for a genuine content defect). It asks the CONTEXT, never the error: not every error after an ended context wraps it, and `errors.Is(err, context.DeadlineExceeded)` was blind to exactly the case that matters — the deadline landing inside the SDK call.
- The document is built the same way the old inline ingest push did: `search.FromJob(row)` + the job-reality signal (`jobview.ClassifyReality`) + widening the canon's geography with its role cluster's (`RoleClusterCount`/`RoleClusterGeo`/`MergeClusterGeography`) — lives in `cmd/search-drain`'s `searchIndexer`, deliberately NOT shared code with `cmd/embed`'s near-identical semantic-index version (each is one small adapter file over a different index; not worth a shared abstraction across two call sites).
- This exists because Meilisearch re-merges its inverted index/facet structures across the WHOLE live index on every push, regardless of batch size — routing every write-path push through one drained queue collapses many small, expensive pushes (formerly one per board per crawl, across ~169 independent `cmd/ingest` processes) into few, fat pushes. "Fat" does not mean "cheap": each push is still 90-180s+ regardless, so the win is fewer total pushes, not fast ones. Before re-enabling the timer after any period it was off, confirm host disk has real headroom (`df -h /`) — a full `reindex` swap-rebuild writes a second copy of the index and, where its guard can measure the disk, refuses to start without room for it (a logged refusal and exit 1, not a crash; the rule, its settings and when the check is skipped are in [docs/agents/workers/search.md](../../../docs/agents/workers/search.md)), so a disk squeeze quietly disables the reconciler that would otherwise paper over a drain worker's mistakes.

## The removal queue

Ordinary closures now update `is_closed = true` through Meilisearch's native
edit-documents-by-function API, preserving text and vectors. Search, facet/distinct
counts and job sitemaps exclude the marker inside the engine; legacy unmarked
records remain eligible. Full replacements clear the marker when a posting reopens.
Duplicate public rows use `is_duplicate` through the same state-checked queue.
Missing and private rows keep physical deletion. The existing
`DeletionStats.Deleted` counts acknowledged queue entries, including markers and
no-ops; it is not a physical-document deletion counter.

**Roll out settings before binaries:** enable `editDocumentsByFunction`, append
`is_closed` and `is_duplicate` to the LIVE jobs index's filterable attributes and await the settings
task, then deploy the reader/worker together. Engine upgrades must verify the
experimental API. Rollback to an old reader requires physically removing marked
documents first, since that reader would not exclude them. The existing rebuild
pause remains in place until contention is measured on the full-size index.

`search_delete_outbox` mirrors `search_outbox`: one publishes current content, the other
rechecks whether the document must be hidden or physically removed. `cmd/search-drain` drains both in one pass — **removals
first, then indexing**, and that order is load-bearing rather than incidental.

`searchdrain.Drain` alternates ONE wave of removals and ONE wave of indexing, with
removals first. Each queue keeps its own `SEARCH_DRAIN_MAX_PER_RUN` budget; deferred
waves count as claimed work without spending attempts. A short indexing wave ends the
indexing pass until the next scheduled invocation, so incoming trickles accumulate. Removals
are rechecked before every indexing wave while their budget remains, even after a short
removal wave: during a long indexing backlog a closure that arrives mid-run is hidden in
the same invocation, at the cost of one more small index mutation per such wave. The drain
does no housekeeping: `search-drain -cleanup`, on its own daily timer, reaps the entries
Claim can never take.
This replaces two exhaustion-based passes: even with a 5,000-entry budget, the indexing
pass spent fifteen minutes sending tiny waves while the next deletion pass waited.

**The next pair of waves is read and handed over while the engine works on the last one**
(`submit` and `settle` in `runner.go` and `deletion.go`, over `search.Async`). Reading a wave of
40,000 took 13-24 minutes with the engine idle, and an idle engine then took the wave's first part
alone and paid for a second pass over the index (2026-12-24). A run's first wave still meets an idle
engine, so a wave's marks (`CloseJobs`, 16-31 s of engine time) are handed over before its documents:
all of its parts are queued by the time the marks are done. At most two pairs are in flight. One
goroutine reads, hands over and settles, and that is what keeps the order: the engine applies tasks
in the order it got them, so a removal prepared after an indexing wave was read lands after it. Do
not move a read or a submit to a goroutine of its own, and settle in the order of the submits,
since settling writes to facetd. For the same reason a rejected wave is retried only after every wave
handed over since is settled: the retry reads its rows again. The call timeout bounds a wave's read
and its wait each on its own, since the next wave is read in between. A wave in flight can therefore
outlive the configured lease, so a claim passes one that reaches past the oldest such wave
(`leaseSeconds`). The gain needs runs of several waves: one that ends after each wave has nothing to
read ahead.

It exists because nothing removed documents incrementally. `ClaimSearchOutboxBatch` filters
`closed_at IS NULL`, so a job that closes is never claimed again and its document simply
persists until the next full swap-rebuild replaces the whole index.
`search.Client.DeleteJobs` was written for exactly this and never wired up — its only callers
were integration tests. Measured on prod 2026-08-18: **19,827 jobs close per day, 4,897 per
3-hour reindex cycle**, and every one of them stayed searchable until the next rebuild.

- **The enqueue rides the closing statement**, as a CTE over the `UPDATE`'s `RETURNING`. Every
  closing query carries it except `CloseMisattributedSourceJobs`, which deliberately queues
  nothing: its 1.47M closures would sit in front of every other Meilisearch task, and the next
  full rebuild drops them anyway. A sweep closes a whole provider's stale postings in
  one round trip, so a per-row enqueue would undo that; riding the statement also makes the
  enqueue atomic (a rolled-back close queues nothing) and exact (only rows that actually
  closed are queued).
- **Those queries are `:one`, not `:execrows`** — the CTE moves the row count out of the
  command tag, so they end in `SELECT count(*) FROM closed`. That is the same `int64` the
  callers already received, so no call site changed. `MarkLivenessExpired` is the exception
  that keeps its `RETURNING`: it closes only sometimes, so its enqueue is a CTE that reads the
  pre-update row and repeats the close condition, rather than one fed by `RETURNING` — which
  reports the new value and so cannot tell a `closed_at` this statement wrote from one it
  left alone.
- **The list of closing queries is hand-kept, and was wrong for as long as nobody re-read it.**
  `cmd/liveness`' age rule and its probe close were both outside the queue until 2026-09-06,
  which is 45-day-old telegram postings and every URL-probed orphan staying searchable until
  the next full rebuild. `TestEveryClosingQueryQueuesTheRemoval` enumerates the family; adding
  a closing statement means adding a line there.
- **NO foreign key to `jobs`, deliberately** — the one place this table must not mirror
  `search_outbox`, which carries `ON DELETE CASCADE`. With a cascading key the sequence "job
  closes → removal queued → the job row is deleted before the drain runs" would delete the
  queued removal too, stranding that document in the index permanently. The asymmetry is real:
  `search_outbox` NEEDS the row, because the drain reads it to build a document; a removal
  needs only the primary key, and the row being gone is the ordinary case.
- **A consequence worth knowing before writing tests:** `TRUNCATE ... CASCADE` only reaches
  tables that reference `jobs`, so this one must be named explicitly. `internal/platform/db`'s
  `truncate` helper does. Leave it out and rows leak between tests, which reads as a passing
  assertion about code that was never touched — it happened while building this.
- **Reopening is checked before removal and repaired at acknowledgment.**
  `PrepareSearchDeletions` briefly locks open public canonical jobs, atomically cancels
  their obsolete removals and queues current content for indexing, then returns only ids
  still needing removal (including missing rows). A later close creates a NEW outbox id,
  so acknowledging the old one cannot erase it. `CompleteSearchDeleteOutbox` atomically
  queues a job reopened DURING the Meilisearch call before discarding its removal.
  `TouchJob` queues closed-to-open transitions too, covering a reopen AFTER acknowledgment.
  Ordinary open-to-open touches remain cheap. A failed preparation skips the whole wave
  for lease-expiry retry rather than fanning out per item or spending attempts.
- **Missing job rows still need removal.** The deletion queue has no cascading job foreign
  key and the preparation returns missing ids; an indexing-style EXISTS guard would
  strand their documents permanently.

- **A search page hides what the queue still holds.** The drain is paused for the whole of a facet rebuild, so a closure can stay in the index for hours (freehire#4040: 112k entries deep at 18:39 on 2026-11-01). `searchHandlers.dropPendingRemovals` asks this table about the ids on the page it is about to serve (`ListPendingSearchRemovals`, a primary-key lookup) and drops the ones queued, lowering `meta.total` by the same count. The queue is the right set to ask because it is exactly the closed-but-indexed postings, and it cannot be handed to Meilisearch as an `id NOT IN` filter the way `hide_seen` is, at that size. It lives in `runJobSearch`; a path that reads the index elsewhere (facets, companies, the agent endpoints that do not go through it) still sees the lag. A queued row alone does not hide a posting: `TouchJob` and `UpsertJob` reopen a posting WITHOUT dequeuing it, so the lookup joins `jobs` and hides only a job that is gone or still closed. The lookup is bounded by `pendingRemovalsTimeout`, so a stalled database serves the page as the index has it. Known limit: a page whose every hit is queued comes back empty although later pages hold matches.
- **Duplicate markers use the removal queue too.** Each marker-writing SQL statement
  atomically queues canonical-to-duplicate transitions. The worker rereads current state
  and marks existing public documents `is_duplicate`, rather than deleting their content.
  Link import uses this same queue without a second direct engine mutation. A release
  during an in-flight status update is repaired by acknowledgment requeueing the now-open
  canonical job. Full rebuilds still omit duplicates and reclaim retained storage.

## How it works
The facet index (`jobs`, plain keyword/facet, no embedder) can otherwise only be refreshed by a full `reindex` — a swap-rebuild from zero on a multi-hour schedule — or by `internal/ingest/linkimport`'s single-document `SubmitJobs` push for its own on-demand imports. `cmd/search-drain` fills the gap `cmd/embed` fills for the semantic index: work flows through `search_outbox`, claimed in waves, indexed in one batch, completed (rows deleted) in one call. The runner lives in `internal/search/searchdrain` behind `Store` + `Indexer` ports (unit-tested with fakes, mirroring `internal/ai/embed/runner_test.go`); `cmd/search-drain` wires the concrete Postgres + Meilisearch adapters. Tuning via `SEARCH_DRAIN_BATCH_SIZE`/`SEARCH_DRAIN_LEASE_SECONDS`/`SEARCH_DRAIN_MAX_ATTEMPTS`/`SEARCH_DRAIN_CALL_TIMEOUT_SECONDS` (`config.LoadSearchDrain`).

## Limitations
- The `freehire-search-drain.timer`/`.service` unit files are NOT tracked in this repo — they live only on host2 (`/etc/systemd/system/`). Since 2026-08-06, `freehire-reindexw.service` (also host2-only) carries `ExecStartPre=+systemctl stop freehire-search-drain.timer` and `ExecStopPost=+systemctl start freehire-search-drain.timer`, so a full facet reindex automatically pauses the drain for its duration and resumes it on exit — success or failure alike — rather than relying on a human remembering the "never stack" discipline above. Added after an incident where the drain was stopped manually during a stuck reindex investigation and never turned back on.
- **The rebuild pauses the drain at its bulk load, through `freehire:pause:search-drain`** (since 2026-11-05), not from its first second: everything before the load only reads Postgres. The key carries a refreshed TTL, so a dead rebuild cannot leave the drain off, and `Drain` checks it between waves and before it retries a rejected one, so a run with a backlog stops too. The paragraph below records the unit-level pause this replaced.
- **The pause stops the SERVICE, not only the timer** (since 2026-09-02; `freehire-reindexw` and `freehire-reindex-dedup` both do it). Stopping only the timer was right while a drain run meant one batch. It stops being true once the queue carries a backlog, because then a run is a loop over the whole queue: on 2026-09-02 the queue stood at 464k and the drain had run for 6h08m when a rebuild started, so the two shared Meilisearch's one serial task queue for three hours — the rebuild at 6.8k docs/min and each 200-document push at 2m13s, against 26k docs/min and 19s once they were separated. It compounds, too: a slower drain grows the backlog, which lengthens the run, which overlaps more of the next rebuild. **Killing a push mid-flight is safe** — the worker's context is SIGTERM-cancelled and an outbox entry is deleted only AFTER its push succeeded, so a cancelled wave stays claimed and its lease expires for the next run to redo.
- **A successful swap is what collapses a backlog**, not the drain: `DeleteSearchOutboxCreatedBefore` purges every entry whose job did not change during the run. The same 2026-09-02 rebuild took the queue from 464k to 158k in one step. A drain that is starving a rebuild is therefore starving the only thing that can catch it up.
