-- migrate: no-transaction
-- Superseded by jobs_company_role_fingerprint_closed_idx (0331): same keys, plus closed_at.
-- Apply only after 0331's index is valid, or every cluster lookup falls back to a scan.
DROP INDEX CONCURRENTLY IF EXISTS jobs_company_role_fingerprint_idx;
