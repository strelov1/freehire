# Adding a document field to the jobs index

A rebuild that adds a field to the indexed document (`description_text`, a new filterable
attribute) opens two windows between the index swap and the moment no previous-version
binary is left running. Plan the rollout for both.

## Reader window

A field that replaces a searchable attribute changes what an old reader may ask for.
`description_text` replaced `description`: the old API sends
`attributesToSearchOn: ["description"]` for `q_fields=description`, the rebuilt index no
longer searches `description`, Meili answers 400 `invalid_attributes_to_search_on`, and the
handler returns 500. Those requests fail until the new binary is out. Other searches keep
working. Release the binary right after the swap to keep the window short.

## Writer window

A previous-version writer (search-drain, linkimport in the API) replaces whole documents
by primary key with its own projection, which lacks the new field. linkimport re-indexes an
existing job on every import, not only new ones, so a repair keyed on `created_at` misses
some of them.

Close the window in this order:

1. Note the time the rebuild starts.
2. Stop `freehire-search-drain.timer` before the rebuild finishes. The rebuild releases the
   drain's pause when it exits, and a drain run already in progress stops at the pause.
   What the stopped drain would have pushed stays in `search_outbox` for the new binary.
3. Release the new binary and wait until the old API process has exited, which ends its
   in-flight imports. Check that `freehire-search-drain.service` is inactive: the drain
   deletes a completed entry by its `id`, so the repair below keeps existing ids only
   because no drain holds a claim while it runs.
4. Queue every job written since the rebuild started. UpsertJob stamps `updated_at` on
   every write, an unchanged re-import included. The insert follows
   EnqueueSearchAgeCrossings: id order and `DO NOTHING`, because a bulk re-stamp in scan
   order deadlocked against ingest's upserts on prod (#4196). An entry already queued is
   pushed from the row as it stands when the drain claims it.

   ```sql
   INSERT INTO search_outbox (job_id, job_posted_at)
   SELECT id, COALESCE(posted_at, created_at) FROM jobs
   WHERE (updated_at >= '<rebuild start>' OR created_at >= '<rebuild start>')
     AND closed_at IS NULL AND NOT is_private
   ORDER BY id
   ON CONFLICT (job_id) DO NOTHING;
   ```

5. Revive the dead letters among them, which `DO NOTHING` leaves skipped. They are few, and
   with the drain stopped none is claimed. The predicate is RequeueSearchOutbox's, so a
   closed or private job keeps its failure record.

   ```sql
   UPDATE search_outbox o SET attempts = 0, last_error = '', failed_at = NULL
   FROM jobs j
   WHERE o.job_id = j.id AND o.failed_at IS NOT NULL
     AND (j.updated_at >= '<rebuild start>' OR j.created_at >= '<rebuild start>')
     AND j.closed_at IS NULL AND NOT j.is_private;
   ```

   Both statements are idempotent: rerun one that aborts.
6. Start the timer again. Meili applies an index's tasks in the order they were enqueued,
   so the new drain's writes land after any old write still queued in Meili.
