-- Reverse of migrations/0349_ingest_run_state_claimed_shards.sql.
--
-- IT IS NOT IN migrations/ AND MUST NOT BE MOVED THERE. The runner is forward-only and
-- initdb executes every *.sql under migrations/ in name order, so a down file living beside
-- its up file would undo the migration on every fresh volume (see
-- 0135_pro_until_sources.down.sql for the full argument).
--
-- Rolling the application back past this change does NOT require this file: the previous
-- scheduler neither reads nor writes claimed_shards, so the column sits there inert. Run it
-- only to put the schema back exactly as it was.
--
-- What the rollback costs. The previous scheduler recounts a provider's run-state rows on
-- every read instead of using the count a run was launched with. For as long as it runs,
-- change a provider's shard count only with freehire-ingest-scheduler.timer stopped and no
-- run of that provider claimed: a run launched under one count is looked up under another,
-- found missing, and released while it still crawls.
--
-- Order: stop the timer, deploy the previous binary, run this file, start the timer. The
-- new scheduler claims through the column, so every tick after the DROP fails with 42703
-- until the previous binary is back. Nothing is lost by the stop, since every claim and
-- every due time is in the database.
--
--   psql "$DATABASE_URL" -f deploy/rollback/0349_ingest_run_state_claimed_shards.down.sql
BEGIN;

ALTER TABLE ingest_run_state DROP COLUMN IF EXISTS claimed_shards;

-- Forget that the migration ever ran, or the runner would skip it when rolling forward and
-- the new scheduler would find no column.
DELETE FROM schema_migrations WHERE version = '0349_ingest_run_state_claimed_shards.sql';

COMMIT;

-- ROLLING FORWARD AGAIN is applying the migration: cmd/migrate sees it unrecorded and runs
-- it, which re-adds the column and backfills the runs claimed at that moment. Nothing else
-- is needed, so there is no .reapply.sql beside this file.
