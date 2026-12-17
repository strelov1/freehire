-- Reverse of migrations/0349_ingest_run_state_claimed_shards.sql.
--
-- IT IS NOT IN migrations/ AND MUST NOT BE MOVED THERE. The runner is forward-only and
-- initdb executes every *.sql under migrations/ in name order, so a down file living beside
-- its up file would undo the migration on every fresh volume (see
-- 0135_pro_until_sources.down.sql for the full argument).
--
-- Run it whenever the application is rolled back past this change, not only to restore the
-- schema. The previous scheduler does not maintain claimed_shards: it never clears a stamp,
-- so a stamp left on a row it claims again would be trusted by the new scheduler on the way
-- forward, name a unit that never existed, and release a live crawl. Dropping the column
-- drops every stamp, and applying the migration again stamps only the runs claimed at that
-- moment.
--
-- What the rollback costs. The previous scheduler recounts a provider's run-state rows on
-- every read instead of using the count a run was launched with, and it does not hold a
-- provider back while its shard layout is changing. For as long as it runs, change a
-- provider's shard count only with freehire-ingest-scheduler.timer stopped and no run of
-- that provider claimed: a run launched under one count is looked up under another, found
-- missing, and released while it still crawls.
--
-- What it needs first. A run claimed under one count and still in flight after the count
-- changed is a run the previous scheduler cannot name: it recounts, asks systemd about a
-- unit that never existed, reads "not found" as a clean end and releases the claim while
-- the crawl runs. This file refuses to run while one exists. List them beforehand with
--
--   SELECT provider, shard, claimed_shards FROM ingest_run_state rs
--    WHERE claimed_at IS NOT NULL AND claimed_shards IS NOT NULL
--      AND claimed_shards <> (SELECT count(*) FROM ingest_run_state p WHERE p.provider = rs.provider);
--
-- and wait until it returns nothing: the new scheduler, while its timer runs, reaps each
-- one as it ends and holds the provider back meanwhile. If the refusal comes after the timer
-- was stopped, nothing reaps the runs that have ended: check
-- `systemctl list-units 'freehire-ingest-run-*'` and release the finished ones by hand.
--
-- Order: wait for that query to come back empty, stop the timer, deploy the previous binary,
-- run this file, start the timer. The new scheduler claims through the column, so every tick
-- after the DROP fails with 42703 until the previous binary is back. Nothing is lost by the
-- stop, since every claim and every due time is in the database.
--
--   psql -v ON_ERROR_STOP=1 "$DATABASE_URL" -f deploy/rollback/0349_ingest_run_state_claimed_shards.down.sql
BEGIN;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ingest_run_state rs
                WHERE rs.claimed_at IS NOT NULL
                  AND rs.claimed_shards IS NOT NULL
                  AND rs.claimed_shards <> (SELECT count(*) FROM ingest_run_state p
                                             WHERE p.provider = rs.provider)) THEN
        RAISE EXCEPTION 'a run claimed under another shard count is still in flight; see the header of this file';
    END IF;
END $$;

ALTER TABLE ingest_run_state DROP COLUMN IF EXISTS claimed_shards;

-- Forget that the migration ever ran, or the runner would skip it when rolling forward and
-- the new scheduler would find no column.
DELETE FROM schema_migrations WHERE version = '0349_ingest_run_state_claimed_shards.sql';

COMMIT;

-- ROLLING FORWARD AGAIN is applying the migration: cmd/migrate sees it unrecorded and runs
-- it, which re-adds the column and backfills the runs claimed at that moment. Nothing else
-- is needed, so there is no .reapply.sql beside this file.
