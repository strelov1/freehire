-- migrate: no-transaction
-- RoleClusterCount runs on every indexed write and job detail read (~75 calls/s on prod) and
-- counts a role cluster's postings, open and closed. On jobs_company_role_fingerprint_idx it
-- had to visit the heap of every member for closed_at, the bulk of its ~13 buffer reads per
-- call. With closed_at in INCLUDE the count is an index-only scan (jobs is ~99% all-visible).
-- 0332 drops the old index, which this one covers for every query that used it.
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY, in a quiet window: the build reads the whole jobs heap
-- (~48 GB). Run it detached (systemd-run), since a CONCURRENTLY build dies with its ssh session
-- and leaves an INVALID index that IF NOT EXISTS then silently keeps; check pg_index.indisvalid
-- and DROP INDEX CONCURRENTLY a failed copy before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_company_role_fingerprint_closed_idx
    ON public.jobs (company_slug, role_fingerprint) INCLUDE (closed_at);
