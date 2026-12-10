-- migrate: no-transaction
-- Superseded by jobs_source_id_open_cover_idx (0338): same keys and predicate, plus company_slug.
-- Apply only after 0338's index is valid, or the per-source open walks (sweeps, ghost
-- cross-check) fall back to heap scans.
DROP INDEX CONCURRENTLY IF EXISTS jobs_source_id_open_extid_idx;
