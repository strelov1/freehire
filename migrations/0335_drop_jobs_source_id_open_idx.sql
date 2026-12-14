-- migrate: no-transaction
-- Superseded by jobs_source_id_open_extid_idx (0334): same keys and predicate, plus external_id
-- and is_private. Apply only after 0334's index is valid, or the per-source open walks (sweeps,
-- ghost cross-check) fall back to scans.
DROP INDEX CONCURRENTLY IF EXISTS jobs_source_id_open_idx;
