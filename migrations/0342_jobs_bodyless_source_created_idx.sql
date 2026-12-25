-- migrate: no-transaction
-- The open seen-set reads (ExistingExternalIDs, ExistingExternalIDsByBoard) withhold a row of
-- the provider that has no description and is younger than the hydration window, and description
-- is the one column they test that no index can carry. This partial index lists exactly those
-- rows by (source, created_at), with id, so the reads collect them as one small index-only range
-- and run the rest index-only on jobs_source_extid_seen_cover_idx (0343) instead of visiting the
-- jobs heap for every stored row of the provider. Keyed by source and created_at, not by id: prod
-- holds ~330k body-less rows, most long past the window, and a lookup of all of them per call
-- cost more than it saved.
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY, together with 0343: the build reads the whole jobs heap.
-- Run it detached (systemd-run), since a CONCURRENTLY build dies with its ssh session and leaves
-- an INVALID index that IF NOT EXISTS then silently keeps. Check pg_index.indisvalid, and
-- DROP INDEX CONCURRENTLY a failed copy before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_bodyless_source_created_idx
    ON public.jobs (source, created_at) INCLUDE (id) WHERE description = '';
