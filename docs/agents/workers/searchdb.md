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

## Blue-green engine upgrade

`search-rollout` upgrades the SearchDB service without taking reads offline.
The serving release A keeps writing while B is built on separate storage,
takes a growing share of reads and then the writes. Either step can go back.
It has been rehearsed on disposable data, not at full size or in production:
[rehearse](#rehearsing) with your releases first.

### What it needs

- Engines whose `GET /capabilities` lists `write_fence`, `unfenced_epoch`,
  `process_identity`, `drain_guard`, `drain_audit`, `rebuild_publish`,
  `numeric_facets`, `empty_null_filters` and the other release's `requires`.
  `check` refuses an older engine: upgrade it with a window.
- `--guard-drain`, not `--read-only`, and for each release its own state
  directory, HTTP and native listeners and key. A release without the fence
  cannot open a fenced engine's catalog until `detach`.
- The same ordered skill registry: profile vectors are positional and nothing
  converts them. Each release declares its `registry` file.
- One source PostgreSQL with [migration 0360](../../../migrations/0360_searchdb_bluegreen.sql)
  and every migration of both releases applied, and no destructive migration
  between them. The migration is inert until `search-rollout init`.
- Memory, disk and database headroom for two complete engines.

### Parts

| Part | Command | Job |
| --- | --- | --- |
| Gateway | `search-rollout gateway` | The only path to both engines. Sends writes to the writer with a fence token, splits reads, compares replies and withdraws a failing standby. |
| Coordinator | `search-rollout check`, `prepare`, `promote`, … | Changes ownership and routing by compare-and-swap in PostgreSQL: a command acts only on the route and step it read. |
| Writer drain | `search-drain -follow` | The only consumer of both outboxes. It queues marks that have no queue entry. |
| Follower | `search-drain -follow` on the standby release | Rebuilds changed documents from PostgreSQL through `/r/<release>`, repeats the writer's freshness expiry, attests how far the standby has caught up and audits it in both directions. |
| Standby build | `reindex` with `FREEHIRE_SEARCHDB_STANDBY=1` | Builds and publishes the standby's jobs index while the writer keeps serving and draining. |

Triggers record every job the standby must apply: queue inserts, visibility
changes, hard deletes and writer acknowledgements. The standby's position is
its own attestation, never a copy of the writer's: it advances once every
transaction that recorded a change before it has ended. Long transactions that
record none do not delay it.

A job that turns private or is hard-deleted leaves every jobs read at once,
and stays out until no release that may answer holds it and no queued or
unfinished write can add it again. Without PostgreSQL's current list a read
fails with 503 after 500 ms. A write whose outcome the gateway never learned is
fenced off by raising the engine's token, then its jobs are queued again. A
hard delete of an already closed job or repost is queued but not hidden.

### Configure

The manifest names each release by the value its workers pass in
`FREEHIRE_SEARCHDB_RELEASE`. Digests, registry and migrations let `check`
compare the artifacts that will run.

```json
{"releases": {
  "a": {"http": "http://10.0.0.1:17802", "native": "10.0.0.1:17803",
        "keyEnv": "SEARCHDB_KEY_A", "requires": [],
        "engine": "/srv/a/freehire-search", "engineSha256": "…",
        "app": "/srv/a/search-drain", "appSha256": "…",
        "registry": "/srv/a/registry.go", "migrations": "/srv/a/migrations"}
}}
```

Add `b` with the same fields: its own addresses, key and paths.
The coordinator and the gateway read `DATABASE_URL`,
`FREEHIRE_SEARCHDB_MANIFEST` (or `-manifest`) and the engine keys named by
`keyEnv`. The gateway also needs `FREEHIRE_SEARCHDB_GATEWAY_KEY`, the only key
clients hold, and listens on loopback or a private network. It uses up to 16
PostgreSQL connections for itself and 32 for forwarded writes.

Every client goes through the gateway. Workers:

```sh
MEILI_URL=http://10.0.0.5:17900
MEILI_MASTER_KEY="$FREEHIRE_SEARCHDB_GATEWAY_KEY"
FREEHIRE_NATIVE_ADDR=10.0.0.5:17901
FREEHIRE_SEARCHDB=1
FREEHIRE_SEARCHDB_RELEASE=a   # the release the binary belongs to
```

The API takes `FREEHIRE_SEARCHDB_URL` and `FREEHIRE_SEARCHDB_KEY` for the
gateway, plus `FREEHIRE_SEARCHDB_ROLLOUT=http://10.0.0.5:17900/rollout`, which
keys its facet cache and first-page snapshot by the rollout generation. The
drain needs a direct PostgreSQL connection: it names its release in
`PGOPTIONS`, and a pooler that drops it makes every claim fail. Run every
`search-drain -follow` with `FREEHIRE_IGNORE_PAUSE=1`: a fleet pause would
stop it, and a rollback waits for the follower.

### Run it

A serves, B is new. Rerunning a command is safe; rerunning `share` restarts
that step's observation. On `rollout state changed concurrently`, read `status`
and decide again.

1. Apply the migrations. Start B's engine on empty state with its own key; no
   client reaches it.
2. `search-rollout init -writer a`, then `search-rollout check -from a -to b`.
3. Start the gateway and move every reader and producer to it. Replace A's drain
   timer with A's `search-drain -follow` and disable old timers. Move every
   client that still writes to A directly and let its requests finish:
   `prepare` refuses it, and `detach` cannot revoke what it sent.
4. `search-rollout prepare -candidate b` checks again, makes both engines refuse
   unfenced writes and starts capturing changes. It refuses while A holds an
   unpublished `jobs_rebuild`.
5. Start B's `search-drain -follow`, then build its jobs index:
   `FREEHIRE_SEARCHDB_STANDBY=1 MEILI_URL=<gateway>/r/b reindex`. The build
   takes the heavy-index lock, leaves facetd alone and judges withholding as of
   the writer's last `search-time-crossings` pass, so B shows what A still shows.
6. Run `reindex-companies` and `build-suggestions` with `MEILI_URL=<gateway>`,
   then with `MEILI_URL=<gateway>/r/b`. B must not be older than A: run both
   from now on.
7. Wait until `search-rollout status` shows B `built`, attested in this epoch,
   with `auditPasses` of at least 1 and no `candidateUnfit`.
8. `search-rollout share 0` compares reads without serving. Then `share 1`,
   `10`, `50`, `100`, one at a time. A larger share needs 15 minutes, 1,000
   candidate requests, 100 comparisons on unchanged data, no mismatch or
   candidate error, p95 and p99 within 1.2 times A's and p99 under one second;
   `-min-dwell`, `-min-requests`, `-min-aligned`, `-max-latency-ratio`,
   `-max-p99` and `-max-mismatch-rate` change these limits. B rebuilds documents
   from current rows, so values computed at indexing time can differ from what A
   stored: if only that differs, set the same `-max-mismatch-rate` on the
   gateway, `share` and `promote`. At 0 one differing reply withdraws B. Each
   release refreshes `reality.class` and view counts on its own, so reads
   filtered or sorted by them and `reality.class` counts are not compared.
9. `search-rollout promote -to b -expected-epoch N`. It refuses before pausing
   anything unless B passed the gate at 100%, its last audit was clean and at
   most `-max-queued` changes wait for A to apply later. Writes answer 503 while
   the follower catches up, both engines are fenced and ownership moves; reads
   continue.
10. Move every writer that sends documents itself (`rollup-views`, marker-only
    `reindex`) to release b: full documents from any release but the writer's
    are refused. A keeps following through at least one peak and one
    maintenance cycle.
11. `search-rollout finish -expected-epoch N+1` once `status` shows B writing,
    then stop A. Before removing the gateway run `search-rollout detach`: it
    then answers writes with 503, B takes unfenced ones but none the gateway
    sent; point the clients at B. `detach` refuses while a hidden job may
    still be indexed or a write has an unknown outcome.

### When something fails

| Event | What happens | What to do |
| --- | --- | --- |
| Three candidate errors in a row, or too many differing replies | The share drops to 0 and B is withdrawn; `status` says why | Fix it; `share 0` resets and starts observation over |
| B is behind by more than 30 s or its follower stopped | A answers B's share | Restart the follower |
| The writer is down, returns 5xx or misses `-attempt-timeout` (3 s) | The previous writer answers if a `promote` handed over from it, it attested in this epoch and it is not withdrawn. A standby that never wrote does not | Repair the writer or roll back |
| B fails after `promote` | Reads return to A | `rollback -to a -expected-epoch N`; it needs A's follower running |
| `promote` cannot reconcile within `-timeout` | It aborts; A writes in a new epoch | Read the reason, repeat the share steps |
| The coordinator stops during a handoff | Writes stay paused with 503, reads go on | Rerun the command, or `abort -expected-epoch N` |
| The outcome of a command is unknown | | Rerun it: a finished handoff answers `already done` |
| The standby lost or restored its state | Marked unbuilt; a restored copy takes no build | Start it empty and repeat the build |

`rollback` goes back only to a release that handed over by `promote`, uses the
same pause and fences without the canary gates, abandons what is in flight to
B and works while B is unreachable: it waits 10 s for the fence, warns and marks
B unbuilt unless its state can be read.

### Refused during an upgrade

Until `finish`, the gateway or the database refuse what B could not
reproduce: full jobs rebuilds on the writer (create, publish and swap), purges
by filter, edits without explicit job IDs other than the freshness expiry,
dropping or reconfiguring a live index, direct writes to companies or
suggestions (whole rebuilds pass), full job documents from a release other than
the writer's, unknown operations, queue claims by any release but the writer's
and writes from a replaced writer. `FREEHIRE_SEARCHDB_ROLLBACK` cannot be
combined with a rollout.

### Limits

- Writes stop while ownership moves, and a writer failure before the standby
  attested means failed reads.
- Run one gateway, under a supervisor: it keeps the read-rerun state in memory.
- At most 50,000 jobs can wait hidden; beyond that jobs reads fail.
- A read that started before a job was hidden may still show it.
- Privacy changes and hard deletes are tracked from `init` on.
- Only the standby is checked: a writer restored from a copy loses writes and
  forgets revoked tokens.
- Companies and suggestions are compared by rebuild time only.
- A release that changes which jobs match a query cannot pass the comparison:
  upgrade it with a window.
- Caches outside the API (CDN, browser) do not follow the rollout.

### Rehearsing

The rehearsal runs the recovery tests, the race cases and A → B → A with every
process separate, against a disposable PostgreSQL under HTTP and native reads.
`FREEHIRE_NATIVE_BIN` is the engine under test, built in
`integrations/freehire/native` of SearchDB; the optional previous one, without
the protocol, must be refused:

```sh
FREEHIRE_NATIVE_BIN=/path/to/freehire-search \
FREEHIRE_PREVIOUS_NATIVE_BIN=/path/to/previous/freehire-search \
SEARCHDB_BLUEGREEN_JOBS=20000 \
  sh scripts/searchdb-rehearsal.sh
```

PostgreSQL comes from the test harness (Docker, or `TESTDB_ADMIN_URL` with
`psql` on `PATH`). The synthetic documents are smaller than real ones: before
production also rehearse on a real export with production traffic.

After a passing run, `SEARCHDB_COVERPROFILE=/absolute/new.out` also writes the
coverage of the three binaries to that new file; killed processes record none.
It needs that engine and PostgreSQL. CI has no engine binary or rehearsal job,
so a local profile is not a CI pass.
