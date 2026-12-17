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
-- missing, and released while it still crawls. Disabling a provider does the same, see below.
--
-- What it needs first. A run in flight under a count other than the one the previous
-- scheduler will use is a run it cannot name: it recounts the provider's rows, asks systemd
-- about a unit that never existed, reads "not found" as a clean end and releases the claim
-- while the crawl runs. The count it will use is the one in ingest_schedule (1 for a
-- provider with no row, DefaultShards), because its first reconcile builds the rows for it,
-- and also the rows as they are now, because that reconcile can fail for a provider and
-- leave them. For a provider it does not track, one that is disabled or has no live board,
-- it drops the idle rows and counts what is left, so a sharded run still going is looked up
-- as an unsharded one; no count is right for that, and a whole-provider run (count 1) is
-- not affected. This file refuses to run while any of the three holds. List them beforehand
-- with
--
--   SELECT rs.provider, rs.shard, rs.claimed_shards
--     FROM ingest_run_state rs LEFT JOIN ingest_schedule s ON s.provider = rs.provider
--    WHERE rs.claimed_at IS NOT NULL AND rs.claimed_shards IS NOT NULL
--      AND (rs.claimed_shards <> COALESCE(s.shards, 1)
--           OR rs.claimed_shards <> (SELECT count(*) FROM ingest_run_state p WHERE p.provider = rs.provider)
--           OR (rs.claimed_shards > 1
--               AND (NOT COALESCE(s.enabled, true)
--                    OR NOT EXISTS (SELECT 1 FROM boards b WHERE b.provider = rs.provider
--                                                            AND b.status IN ('pending', 'active')))));
--
-- and wait until it returns nothing: the new scheduler, while its timer runs, reaps each
-- one as it ends, brings the rows to the schedule's count and holds the provider back
-- meanwhile. If the refusal comes after the timer was stopped, nothing reaps the runs that
-- have ended: check `systemctl list-units 'freehire-ingest-run-*'` and release the finished
-- ones by hand.
--
-- It also refuses while a provider's shard rows have a gap, claimed or not. Rows 1 and 3 are
-- what a count lowered from 3 to 1 leaves for a tick when shard 3 was running, until the new
-- scheduler drops the surplus. The previous scheduler takes `--shard=i/n` from the row count,
-- so it would launch 1/2 and leave the rest of the provider unread, or have the worker reject
-- 3/2. Its first reconcile closes a gap, so this matters only if that reconcile fails for the
-- provider. List them with
--
--   SELECT provider FROM ingest_run_state GROUP BY provider HAVING count(*) <> max(shard);
--
-- and wait for that to return nothing as well: the new scheduler closes a gap within a tick,
-- or when the run holding the odd row ends.
--
-- Order: wait for both queries to come back empty, stop the timer, deploy the previous
-- binary, run this file, start the timer. The new scheduler claims through the column, so
-- every tick after the DROP fails with 42703 until the previous binary is back. Nothing is
-- lost by the stop, since every claim and every due time is in the database.
--
-- The check sees the schedule as it is when this file runs, and nothing holds it still
-- afterwards. From the queries above until the previous scheduler has run its first tick, make
-- no schedule edit (shard count, enabled) and retire no board: an edit in between is the one
-- thing the check cannot see.
--
--   psql -v ON_ERROR_STOP=1 "$DATABASE_URL" -f deploy/rollback/0349_ingest_run_state_claimed_shards.down.sql
BEGIN;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ingest_run_state rs
                LEFT JOIN ingest_schedule s ON s.provider = rs.provider
                WHERE rs.claimed_at IS NOT NULL
                  AND rs.claimed_shards IS NOT NULL
                  AND (rs.claimed_shards <> COALESCE(s.shards, 1)
                       OR rs.claimed_shards <> (SELECT count(*) FROM ingest_run_state p
                                                 WHERE p.provider = rs.provider)
                       OR (rs.claimed_shards > 1
                           AND (NOT COALESCE(s.enabled, true)
                                OR NOT EXISTS (SELECT 1 FROM boards b
                                                WHERE b.provider = rs.provider
                                                  AND b.status IN ('pending', 'active'))))))
       OR EXISTS (SELECT 1 FROM ingest_run_state GROUP BY provider HAVING count(*) <> max(shard)) THEN
        RAISE EXCEPTION 'the run state is not settled (a run under another shard count, or a gap in a provider''s shard rows); see the header of this file';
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
