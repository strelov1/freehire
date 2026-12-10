-- migrate: no-transaction
-- The board-scoped sweep (CloseUnseenJobsForBoards) is the heaviest disk reader left on prod:
-- ~190 MB read per call, ~1,400 calls a day. It walks every open row of one provider and filters
-- on external_id LIKE ANY(board patterns) and is_private. jobs_source_id_open_idx holds only
-- (source, id), so each of those rows costs a jobs heap visit, about one page per row: a cold
-- icims sweep (250k open rows) reads ~230k heap pages, almost all to drop rows of boards the
-- run did not cover. With external_id and is_private in INCLUDE the filter runs on the index
-- (jobs is ~99% all-visible, so an index-only scan) and the heap is read only for the rows
-- that pass it. 0335 drops the old index, which this one covers for every query that used it
-- (the ghost cross-check keyset walk among them).
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY, in a quiet window: the build reads the whole jobs heap
-- (~48 GB). Run it detached (systemd-run), since a CONCURRENTLY build dies with its ssh session
-- and leaves an INVALID index that IF NOT EXISTS then silently keeps; check pg_index.indisvalid
-- and DROP INDEX CONCURRENTLY a failed copy before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_source_id_open_extid_idx
    ON public.jobs (source, id) INCLUDE (external_id, is_private) WHERE closed_at IS NULL;
