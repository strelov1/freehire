-- migrate: no-transaction
-- Superseded by jobs_source_extid_seen_cover_idx (0343): same keys and operator class, plus
-- INCLUDE columns. Apply only after 0343's index is valid, or every board-scoped read and close
-- falls back to walking the provider's whole range.
DROP INDEX CONCURRENTLY IF EXISTS jobs_source_extid_pattern_idx;
