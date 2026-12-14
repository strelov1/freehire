-- migrate: no-transaction
-- The fuzzy pass's worklist (CompaniesWithFuzzyDedupCandidates) has a second arm: companies
-- that carry an open fuzzy marker, which may need a RELEASE. Without an index for it, that arm
-- walks every open row (jobs_open_id_idx plus a heap visit each), ~170 GB read per run on prod.
-- A partial index on the marked rows is small (hundreds of thousands of rows) and makes the arm
-- an index scan over exactly those rows. The first arm is served index-only by
-- jobs_open_fuzzy_candidate_idx (0276).
--
-- APPLY TO PROD BY HAND BEFORE DEPLOY, in a quiet window: the build reads the whole jobs heap.
-- Run it detached (systemd-run), since a CONCURRENTLY build dies with its ssh session and leaves
-- an INVALID index that IF NOT EXISTS then silently keeps. Check pg_index.indisvalid, and
-- DROP INDEX CONCURRENTLY a failed copy before retrying.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_open_fuzzy_marked_idx
    ON public.jobs (company_slug)
    WHERE closed_at IS NULL AND duplicate_of_fuzzy IS NOT NULL;
