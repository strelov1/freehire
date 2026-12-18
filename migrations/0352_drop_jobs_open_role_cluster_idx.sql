-- migrate: no-transaction
-- Superseded by jobs_open_role_cluster_cover_idx (0351): same keys and predicate, plus INCLUDE columns.
-- Apply only after 0351's index is valid, or the role-duplicate reads fall back to scanning each
-- company's open rows through another index.
DROP INDEX CONCURRENTLY IF EXISTS jobs_open_role_cluster_idx;
