-- name: ListIngestCompanyBlocklist :many
-- Read once per ingest process; the table is a short operator-curated list.
SELECT company_slug, source
FROM ingest_company_blocklist;
