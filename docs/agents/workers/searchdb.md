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

## Moving writes

For either direction, take public search reads out of service before
stopping the old writer. Keep them offline until the target is ready,
the API points to it, and stale web caches have been cleared. Once the
new drain acknowledges a deletion, the old index can still contain the
job and the shared queue no longer flags it for removal.

Apply [migration 0359](../../../migrations/0359_searchdb_recovery.sql).
Stop the `search-drain` and `rollup-views` timers and wait for both services to exit
**before** scanning jobs for the initial SearchDB build. Leave both timers
stopped through the writer switch. The per-worker Redis pause is insufficient
because `reindex` clears it on completion. Meilisearch acknowledgements remove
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

Restart the timers only once both services point to SearchDB. Verify that
`rollup-views` processes the retained logs and updates view counts. Run one active
`search-drain` against the original PostgreSQL database. It needs
a direct or session-pooled connection for its advisory lock. Two engines
draining the same queues can each miss changes. A full SearchDB rebuild
leaves the queues for the drain to acknowledge.

Start the service with `--guard-drain` before restoring a stopped catalogue.
The drain requeues changes acknowledged since that copy. A guarded run scans
both catalogues from the start in 256-row pages before applying repairs. Budget
time for the entire scan on each guarded run. Normal runs check one page per
side. Require both walks to finish, the queues to clear, the drain to succeed
and `/health` to return 200 before routing reads. Preserve both recovery tables in PostgreSQL backups.
A different source identity, lost history or an untrusted snapshot requires
a fresh rebuild. Companies and suggestions have independent rebuilds.
Before serving a restored snapshot, reconcile indexed view counts with
PostgreSQL. The audit omits them and replaying new view deltas alone misses
earlier changes. Rebuild jobs from current rows if necessary, then repeat
the readiness checks above.

A failed removal keeps the guard active. Inspect its `last_error` and fix the
cause. Bind `$1` to the verified job ID and run the following statement.
Require exactly one updated row, rerun the drain and verify visibility.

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

To test recovery, set `FREEHIRE_NATIVE_BIN` to the absolute path of the
`freehire-search` executable and `FREEHIRE_REGISTRY` to this checkout's
`internal/dict/skillvec/registry.go`. With the usual disposable test PostgreSQL,
run `sh scripts/heavy.sh go test -count=1 -tags=integration -run '^TestSearchDBRecovery$' ./cmd/search-drain`.
