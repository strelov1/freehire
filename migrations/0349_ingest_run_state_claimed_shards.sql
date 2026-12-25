-- claimed_shards: how many shards a run was LAUNCHED with, stamped by the claim and cleared
-- when the run finishes (ingestsched, ClaimDue*Runs and RecordRunFinish).
--
-- The scheduler names a run's transient unit from that count: `--shard=i/n`, and a
-- `-<i>` suffix on the unit only when n > 1. It then asks the service manager about THAT
-- unit on every later tick, to learn whether the run ended. The count used to be worked out
-- again on each read, as the number of ingest_run_state rows the provider has, so a shard
-- count that changed while a run was in flight made the reaper ask about a unit that never
-- existed. systemd answers "not found" for it, which the reaper reads as a run that ended
-- cleanly: the claim was released while the crawl was still running, its finish was lost,
-- and the next due time could launch a second crawl on top of it. The same count also
-- decides which pool (heavy or light) a run is counted in, so the pool it was claimed from
-- and the pool it was counted in could differ.
--
-- Nullable: unclaimed rows have no count. A claim made by a binary that predates this
-- column leaves it NULL, and the in-flight queries fall back to the live row count for such
-- a row, which is what they did for every row before.
--
-- Expansive: apply before deploying the binary that reads it. The previous binary neither
-- reads nor writes it, so migrating first is safe. Deploy right after migrating, though.
-- The previous binary never clears a stamp, so the runs it claims carry none or a left-over
-- one (a run it finishes leaves its backfilled count on a row it claims again). The queries
-- ignore a stamp on an unclaimed row and the new binary's next claim overwrites it, but
-- nothing tells a left-over stamp on a row the previous binary claimed from a true one, so
-- such a run is named from the provider's row count, and a count that changes while it is in
-- flight names the wrong unit. A shard-count edit changes it, and so does disabling the
-- provider (or retiring its last live board): the sweep drops the idle rows of a provider
-- the scheduler no longer tracks. Do neither from applying this migration until
--
--   SELECT provider, shard FROM ingest_run_state WHERE claimed_at < '<when the deploy ended>'
--
-- returns nothing; every claim after the deploy carries its own count.
--
-- squawk-ignore prefer-bigint-over-int -- a shard count within its provider; at most 64
ALTER TABLE ingest_run_state ADD COLUMN IF NOT EXISTS claimed_shards int CHECK (claimed_shards > 0);

-- Runs claimed right now were launched before this column existed, and no record says with
-- what. The live row count stands in only where the rows are what ingest_schedule asks for:
-- exactly 1..n for its n (1 for a provider with no row), the layout a claim is only ever
-- made on. Rows a sweep or a resize left behind say nothing about the run, and a stamp would
-- pin their count where the recount the reaper used until now follows the rows back once
-- they are rebuilt, so such a run stays without a count and is read as it always was. Only
-- rows still without a count, so applying this file again cannot overwrite one a claim
-- recorded.
UPDATE ingest_run_state rs
SET claimed_shards = layout.shards
FROM (
    SELECT l.provider, count(*)::int AS shards
      FROM ingest_run_state l
      LEFT JOIN ingest_schedule s ON s.provider = l.provider
     GROUP BY l.provider, s.shards
    HAVING count(*) = max(l.shard)
       AND count(*) = COALESCE(s.shards, 1)
) layout
WHERE layout.provider = rs.provider
  AND rs.claimed_at IS NOT NULL
  AND rs.claimed_shards IS NULL;

COMMENT ON COLUMN ingest_run_state.claimed_shards IS
    'The shard count the current claim was launched with: the unit name and the --shard=i/n '
    'selector come from it, and the in-flight queries read it back instead of recounting. '
    'NULL while the row is unclaimed.';
