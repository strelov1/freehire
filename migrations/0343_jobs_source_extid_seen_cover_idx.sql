-- migrate: no-transaction
-- The provider-wide seen-set (ExistingExternalIDs) was the heaviest disk reader on prod: every
-- stored row of the provider, closed ones included, read through the jobs heap plus a
-- job_activity probe each (~1.4 GB a call for linkedin, hundreds of calls a day). This index is
-- jobs_source_extid_pattern_idx (0026) plus every other jobs column those reads test or return,
-- so with 0342 they run index-only. Its keys and operator class are 0026's, so it serves every
-- statement that index did (board ranges, prefix LIKE patterns); 0344 drops 0026's index.
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY, in a quiet window: the build reads the whole jobs heap
-- (~49 GB) and sorts every row. Run it detached (systemd-run), since a CONCURRENTLY build dies
-- with its ssh session and leaves an INVALID index that IF NOT EXISTS then silently keeps. Check
-- pg_index.indisvalid, and DROP INDEX CONCURRENTLY a failed copy before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_source_extid_seen_cover_idx
    ON public.jobs (source, external_id text_pattern_ops)
    INCLUDE (id, is_tech, created_at, application_deadline);
