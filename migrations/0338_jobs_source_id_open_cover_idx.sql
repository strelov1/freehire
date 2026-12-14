-- migrate: no-transaction
-- The company-scoped sweep (CloseUnseenJobs) became the heaviest disk reader after 0334 fixed
-- the board-scoped one: ~58 MB read per call, the most-called close on prod. It has the same
-- problem 0334 solved for CloseUnseenJobsForBoards. A locking scan cannot be index-only, so it
-- reads every candidate row through the jobs heap. On prod the plan was a BitmapAnd of
-- jobs_source_id_idx (every row of the source, closed ones included) and
-- jobs_open_company_created_at_id_idx, then a heap visit per open row of the crawled companies
-- to check source and is_private. This index is 0334's plus company_slug in INCLUDE. With it the
-- prefilter of CloseUnseenJobs runs index-only over the provider's open rows, as
-- CloseUnseenJobsForBoards' already does. Both sweeps of one ingest run then walk the same
-- index range, and the second walk finds it in cache. 0339 drops 0334's index, which this one
-- covers for every query that used it: same keys, same predicate, a superset of its columns.
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY, in a quiet window: the build reads the whole jobs heap
-- (~48 GB). Run it detached (systemd-run), since a CONCURRENTLY build dies with its ssh session
-- and leaves an INVALID index that IF NOT EXISTS then silently keeps. Check pg_index.indisvalid,
-- and DROP INDEX CONCURRENTLY a failed copy before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_source_id_open_cover_idx
    ON public.jobs (source, id) INCLUDE (external_id, is_private, company_slug) WHERE closed_at IS NULL;
