-- migrate: no-transaction
-- The duplicate-closure walks (ListJobCopies, DuplicateClosureGeoAll, DuplicateClosureGeoFor) follow
-- duplicate_of from an owner down to its open members. jobs_duplicate_of_idx (0012) lists the closed
-- members too and cannot tell them apart, so a walk reads the heap row of each one just to drop it.
-- About half of prod's ~14M duplicates are closed, and a job page asks for the copies of a closed
-- posting as well: groups with 5-9 thousand closed members and no open one took ~12 s on a cold cache
-- (2026-12-24). This index holds the open members only. 0012's index stays: a DELETE from jobs checks
-- the duplicate_of foreign key against every row, closed ones included.
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY, in a quiet window: the build reads the whole jobs heap (~55 GB).
-- Run it detached (systemd-run), since a CONCURRENTLY build dies with its ssh session and leaves an
-- INVALID index that IF NOT EXISTS then silently keeps. Check pg_index.indisvalid, and DROP INDEX
-- CONCURRENTLY a failed copy before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_open_duplicate_of_idx
    ON public.jobs (duplicate_of)
    WHERE closed_at IS NULL AND duplicate_of IS NOT NULL;
