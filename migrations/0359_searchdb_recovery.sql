-- Apply before enabling FREEHIRE_SEARCHDB on the jobs drain. PostgreSQL
-- keeps the source identity and the most recent acknowledged revision for
-- each job independently of the search node. Preserve an existing ledger
-- if this database has already hosted a SearchDB trial.
CREATE TABLE IF NOT EXISTS searchdb_origin (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    source text NOT NULL DEFAULT replace(gen_random_uuid()::text, '-', ''),
    high_water bigint NOT NULL DEFAULT 0 CHECK (high_water >= 0)
);
INSERT INTO searchdb_origin DEFAULT VALUES ON CONFLICT DO NOTHING;

-- Only the last successful change of an ID matters. A hard deletion must survive
-- the job itself, so there is intentionally no foreign key to jobs.
CREATE TABLE IF NOT EXISTS searchdb_acked (
    job_id bigint PRIMARY KEY,
    seq bigint NOT NULL UNIQUE
);
