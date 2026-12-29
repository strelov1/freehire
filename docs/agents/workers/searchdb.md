# SearchDB rollout and rollback

## Temporary API reads

Keep `MEILI_URL` and `MEILI_MASTER_KEY` on Meilisearch. Configure
`FREEHIRE_SEARCHDB_URL` and `FREEHIRE_SEARCHDB_KEY` for the API once.
Optionally set `FREEHIRE_NATIVE_ADDR` to the same node's TCP `host:port`
for searches and grouped facets. The key travels in plaintext over TCP.
Use loopback or an encrypted private link.

1. Check that SearchDB has current jobs, companies and suggestions and
   that its health check passes. Keep the drain and workers on Meilisearch.
   This switch does not replicate writes. Keep trials on an isolated API
   unless both indexes continuously receive and apply changes, including
   removals. A snapshot can still return jobs deleted after it was built.
2. Set `FREEHIRE_SEARCHDB=1` **only on the API** and restart it. SearchDB
   handles filter-only queries too. The API skips facetd and uses separate
   Redis facet keys. Link imports leave indexing to the active drain.
   Verify job search and facet counts directly on the API.
3. To roll back, set `FREEHIRE_SEARCHDB=0` and restart the API. It uses the
   original Meilisearch credentials and facet routing even if the SearchDB
   node is down. Restart web servers to clear in-memory counts immediately.
   Otherwise most counts expire in ten minutes. Role-page skills and the
   salary country picker can remain cached for up to 24 hours.

Removing only `FREEHIRE_NATIVE_ADDR` switches SearchDB to HTTP on restart.
It leaves the selected engine unchanged.

## Keeping Meilisearch current during a SearchDB trial

This mode is off by default. It changes the writers. Follow the
[writer handoff](#moving-writes) below, starting from matching catalogues.
The mirror only covers new changes. An old snapshot still needs reconciliation.

- Configure a single `search-drain`, `rollup-views`, marker-only `reindex`,
  `reindex-companies` and `build-suggestions` with `FREEHIRE_SEARCHDB=1`.
  Point `MEILI_URL` and `MEILI_MASTER_KEY` at SearchDB.
  On these workers set `FREEHIRE_SEARCHDB_ROLLBACK=1` and
  supply separate `MEILI_ROLLBACK_URL` and `MEILI_ROLLBACK_KEY` for Meilisearch.
  Use distinct trusted origins and keys. Use loopback, encrypted private
  links or HTTPS. Keep worker settings separate from the API environment.
- Check the Meilisearch jobs index is populated and both visibility markers
  are filterable. Enable `editDocumentsByFunction`. The mirror checks metadata
  and feature availability before queue claims and direct writes. Database
  view aggregation and marker passes continue if the mirror is unavailable.
- SearchDB workers ignore `FACETD_URL`. If the fallback API uses facetd, first
  verify it is current and `facetd_outbox` is empty. Set `FACETD_ROLLBACK_URL`
  explicitly for the drain and marker pass. Otherwise leave it unset and
  route rollback counts to Meilisearch.
- Each outbox wave requires positive jobs task receipts from both engines
  and a generation receipt from the optional facetd mirror. A partial write
  can be visible on one side. Stop public reads on any stale backend, repair
  connectivity and let the lease expire. Verify retries succeed, both queues
  clear and removals agree before resuming. A mirror outage delays fresh jobs.
- The view worker pushes the same absolute counts to both indexes. Its usual
  time budget and best-effort delivery still apply. Reconcile missed counts
  after any failed or truncated run. The marker pass repeats stale-class
  edits on each run. Do not run a full jobs rebuild during the trial.
- Keep the existing daily timers for `reindex-companies` and `build-suggestions`.
  Each worker reads one dataset under the shared index lock. Suggestions
  use the primary jobs facets and the PostgreSQL demand counters. Both engines
  receive the same batches. Use writable endpoints with index management
  permissions. A read-only shadow cannot serve as a worker target.
- Both staging indexes must finish before the first swap. Each engine swaps
  independently, starting with SearchDB. On a partial swap, repair the failed
  target and rerun that worker. A skipped run due to lock contention also
  needs a retry. Check the completion logs and compare company and suggestion
  results before changing reads. The API reloads the dictionary hourly.
- Once both sides are current, use the [API switch](#temporary-api-reads)
  independently. Keep the mirror active for read rollback. To move writes
  back, follow the [full rollback](#returning-to-meilisearch-after-moving-writes)
  and clear the mirror flags and credentials from all five workers before restart.

## Moving writes

For either direction, take public search reads out of service before
stopping the old writer. Keep them offline until the target is ready,
the API points to it, and stale web caches have been cleared. Once the
new drain acknowledges a deletion, the old index can still contain the
job and the shared queue no longer flags it for removal.

Apply [migration 0359](../../../migrations/0359_searchdb_recovery.sql).
Stop the `search-drain` and `rollup-views` timers and wait for both services to exit
**before** scanning jobs for the initial SearchDB build. Leave both timers
stopped through the writer switch. Meilisearch acknowledgements remove
queue entries without recording them in `searchdb_acked`. The view worker
pushes changed counts directly, outside the queue. Retain its input logs
so it can process them after the switch.

Keep changes queued throughout the build. Bootstrap current jobs, companies
and suggestions on a separate node. Coordinate other writers such as
`resolve-url`, `reindex-companies` and `build-suggestions` with the switch.
For a full migration, set `FREEHIRE_SEARCHDB=1` on each search worker with
its own `MEILI_URL` and `MEILI_MASTER_KEY` pointing to SearchDB. Writes,
rebuilds, task checks and document fetches use that HTTP listener. Use
the dedicated SearchDB settings above for the API.

Restart the timers only once both services point to SearchDB: `search-drain`
first, and `rollup-views` once the drain has [published the loaded index](#first-load).
Counts pushed earlier reach only the index it replaces. Verify that `rollup-views`
processes the retained logs and updates view counts. Run one active
`search-drain` against the original PostgreSQL database. It needs
a direct or session-pooled connection for its advisory lock. Two engines
draining the same queues can each miss changes. A full SearchDB rebuild
leaves the queues for the drain to acknowledge.

### First load

A drain refuses an index with no saved position and claims nothing. Stop the
old writer, run `reindex` with `FREEHIRE_SEARCHDB=1`, then start `search-drain`.
`reindex` loads `jobs_rebuild`, records on it where `searchdb_origin` stood
before the scan and exits without swapping. The drain run replays what was
acknowledged since and publishes the index as `jobs`. If the position cannot
be saved, `reindex` exits 1 and drops `jobs_rebuild`.

For an imported dump, read `SELECT high_water FROM searchdb_origin` **before**
taking the dump and run the drain once with `-loaded-at=<that value>`. The
value 0 replays the whole log. The flag is refused once a position is saved.

### Rebuilding the live index

Run `reindex` with `FREEHIRE_SEARCHDB=1` again when index settings or the
document shape change, or when the live position no longer agrees with
`searchdb_origin`. Reads keep running, and so does the drain unless the
positions disagree: then it exits 1 until the rebuilt index is published.
SearchDB needs memory and disk for a second copy of the jobs index. Run
`reindex` itself, not a unit that stops the drain for the length of a rebuild.

The next drain run replays into `jobs_rebuild` what was acknowledged since the
scan began and the queued jobs that a run has already taken, then publishes it.
The queues wait while it does both. Publishing a large index takes minutes, so a
proxy between the drain and the service must not time out sooner. A successful
run logs `SearchDB rebuild published` with the position and the replayed and
rejected IDs. A failed one logs `SearchDB rebuild not published` with the
reason, works on the live index as usual and exits 1. The next run resumes the
log from the last saved batch and takes the queued jobs again.

A service restart before publication deletes `jobs_rebuild`: run `reindex`
again. To give up a rebuild, send `DELETE /indexes/jobs_rebuild`. View counts
and stale marks pushed while it loads reach only the old index. The next
`REINDEX_DEDUP_ONLY=1` run marks stale jobs again. Reconcile view counts with
PostgreSQL after publication.

### Restarts and restored copies

Start the service with `--guard-drain`. Its position says that everything
acknowledged through it is in the index. A guarded drain reads the newer IDs
from `searchdb_acked`, writes their current rows to SearchDB and saves the
position after each batch, so a stopped run resumes there. Reads open when the
position reaches the log's end, at once if nothing is newer. Queued changes,
dead letters and an unavailable rollback mirror do not keep them closed.

An unavailable engine, a call past its timeout or a failed removal stops the
run with reads closed. A document rejected on its own moves to `search_outbox`
and does not block reads. Check that queue for dead letters. If the engine
restarts during a run, that run stops claiming and exits 1, and reads stay
closed until the next one catches the engine up.

Each run then compares both catalogues for up to 10 seconds, continuing from
the saved cursors. A failed comparison exits 1 and leaves reads open.

Require the drain to succeed and `/health` to return 200 before routing reads.
Preserve both recovery tables in PostgreSQL backups. A different source
identity, lost history or an untrusted snapshot requires a fresh rebuild.
After restoring PostgreSQL from a backup, give the log a new identity before
the drain runs, then rebuild. The engine still holds changes made after the
backup, and new acknowledgements would take their numbers unnoticed.

```sql
UPDATE searchdb_origin SET source=replace(gen_random_uuid()::text,'-','');
```

Companies and suggestions have independent rebuilds. Before serving a restored
snapshot, reconcile indexed view counts with PostgreSQL. The audit omits them
and replaying new view deltas alone misses earlier changes. Rebuild jobs from
current rows if necessary, then repeat the readiness checks above.

A dead-lettered removal leaves its job searchable. Inspect its `last_error`
and fix the cause. Bind `$1` to the verified job ID and run the following
statement. Require exactly one updated row, rerun the drain and verify
visibility.

```sql
UPDATE search_delete_outbox
SET attempts=0, failed_at=NULL, last_error=''
WHERE job_id=$1 AND failed_at IS NOT NULL AND claimed_at IS NULL;
```

### Returning to Meilisearch after moving writes

1. Take SearchDB reads offline. Stop both timers, wait for the services to finish and retain pending
   view logs. Quiesce other direct writers as during the forward switch.
2. Restore the Meilisearch URL and key for every search worker, unset
   `FREEHIRE_SEARCHDB` and `FREEHIRE_NATIVE_ADDR` there and rebuild or
   reconcile jobs (including view counts), companies and suggestions.
3. Start both timers (`search-drain` and `rollup-views`). Verify successful
   runs, drained queues, current view counts and healthy Meilisearch reads.
   Check facetd freshness before enabling its routing.
4. Return API reads as described in [Temporary API reads](#temporary-api-reads)
   and verify search and facet results internally. Clear web caches before
   reopening public reads.

### Testing recovery

To test recovery and rebuilds, set `FREEHIRE_NATIVE_BIN` to the absolute path of
the `freehire-search` executable. With the usual disposable test PostgreSQL,
run `sh scripts/heavy.sh go test -count=1 -tags=integration -run SearchDB ./cmd/search-drain`.
With the same variable, `-run Parity ./internal/search/facetidx` compares
SearchDB's filters and facet counts with facetd's on random queries.
