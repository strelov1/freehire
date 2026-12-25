-- migrate: no-transaction
-- The role-duplicate recompute (RecomputeRoleDuplicatesForCompanies) was the slowest batch statement on
-- prod: ~15 s a call for 500 companies, 14.3 s of it reading the jobs heap (~29k pages a call), because
-- jobs_open_role_cluster_idx (0013) holds only the keys and every open row of the batch was fetched from
-- the heap for its id and is_private. This index is 0013's keys and predicate plus every jobs column the
-- recompute reads, so its canon and target scans run index-only and the heap is read only for the rows
-- whose marker actually changes. Same keys and predicate, so it serves every statement 0013's index did;
-- 0352 drops that one.
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY: the build reads the whole jobs heap (~53 GB). Run it detached
-- (systemd-run), since a CONCURRENTLY build dies with its ssh session and leaves an INVALID index that
-- IF NOT EXISTS then silently keeps. Check pg_index.indisvalid, and DROP INDEX CONCURRENTLY a failed copy
-- before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_open_role_cluster_cover_idx
    ON public.jobs (company_slug, role_fingerprint)
    INCLUDE (id, is_private, duplicate_of, duplicate_of_role)
    WHERE closed_at IS NULL AND role_fingerprint <> '';
