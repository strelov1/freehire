-- Companies the crawl ingest refuses to write (fake employers posting through aggregators).
--
-- Populated by an operator with plain SQL; no code writes it. cmd/ingest reads it once at
-- startup, so a change takes effect on the next ingest run.
--
-- New, empty table: a plain CREATE UNIQUE INDEX has nothing to scan.
CREATE TABLE IF NOT EXISTS ingest_company_blocklist (
    company_slug text NOT NULL,
    source       text,
    reason       text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS ingest_company_blocklist_slug_source_key
    ON ingest_company_blocklist (company_slug, coalesce(source, ''));

COMMENT ON TABLE ingest_company_blocklist IS
    'Companies cmd/ingest skips: a job whose company slug matches (and whose source matches, '
    'or the row has no source) is not written. Loaded once per ingest process.';

COMMENT ON COLUMN ingest_company_blocklist.company_slug IS
    'jobs.company_slug of the blocked employer, matched exactly.';

COMMENT ON COLUMN ingest_company_blocklist.source IS
    'jobs.source the block applies to; NULL blocks the company on every source.';
