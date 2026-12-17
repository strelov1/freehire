-- name: ListSchedulableProviders :many
-- Every provider the scheduler may run, with its override if it has one.
--
-- The roster is boards, and the LEFT JOIN is what makes ingest_schedule a set of
-- OVERRIDES rather than the roster: a provider with a live board and no schedule row comes
-- back with NULLs, which the caller resolves to documented defaults. An INNER JOIN here
-- would silently unschedule every unconfigured provider, which is the exact failure this
-- table was built to remove.
SELECT b.provider,
       s.shards,
       s.cadence_sec,
       s.timeout_sec,
       s.enabled,
       s.disabled_reason,
       s.notes,
       s.managed,
       s.heavy
FROM (SELECT DISTINCT provider FROM boards WHERE status IN ('pending', 'active')) b
LEFT JOIN ingest_schedule s ON s.provider = b.provider
ORDER BY b.provider;

-- name: EnsureRunStateShards :exec
-- Materialise the (provider, 1..shards) rows a provider needs. ON CONFLICT DO NOTHING is
-- load-bearing: an existing shard keeps its next_due_at, which is the fleet's stagger, and
-- resetting it would bunch a provider's whole cycle onto one minute.
--
-- A new shard is due immediately. That is deliberate — a shard that has never run has no
-- schedule to respect, and the concurrency cap is what keeps a fresh 24-way provider from
-- taking the whole fleet at once.
--
-- `shards` is what ingest_schedule says NOW, read inside this statement and not handed in by
-- the tick, whose settings are as old as its start: one statement is one snapshot, so a
-- count and the rows an operator wrote with it in one transaction are seen whole or not at
-- all. No row means the default, passed as an argument for the reason UpsertIngestSchedule
-- gives; the column's CHECK (1..64) bounds the series.
INSERT INTO ingest_run_state (provider, shard, next_due_at)
SELECT sqlc.arg(provider), g, now()
FROM generate_series(1, COALESCE(
        (SELECT s.shards FROM ingest_schedule s WHERE s.provider = sqlc.arg(provider)),
        sqlc.arg(default_shards)::int)) AS g
ON CONFLICT (provider, shard) DO NOTHING;

-- name: DeleteSurplusRunStateShards :exec
-- Drop the shards left over from a higher shard count.
--
-- The count is read inside the statement, as in EnsureRunStateShards, and here a stale one
-- is destructive: a tick that read its settings just before an operator raised a provider
-- from 1 shard to 3 would delete the rows 2 and 3 the operator seeded in the same
-- transaction, stagger and all, and the next tick would recreate them due at once.
--
-- A CLAIMED row is left alone. Deleting one would erase the scheduler's only record that a
-- crawl is still executing, so the fleet would under-count itself and launch past its cap —
-- and the surviving run would finish with nothing to report to. The row goes on the next
-- tick after it is reaped; until then the provider launches nothing (the layout gate in
-- ClaimDueHeavyRuns), so the extra row changes no run's shard count.
DELETE FROM ingest_run_state rs
WHERE rs.provider = sqlc.arg(provider)
  AND rs.shard > COALESCE(
        (SELECT s.shards FROM ingest_schedule s WHERE s.provider = sqlc.arg(provider)),
        sqlc.arg(default_shards)::int)
  AND rs.claimed_at IS NULL;

-- name: DeleteRunStateForUnlistedProviders :exec
-- Forget the providers that are no longer eligible — every board retired, or the adapter
-- gone. This is the sweep gen-ingest-timers.sh promised in its header and never had: under
-- it, a provider's timer survived forever and kept crawling nothing (careerspage ran empty
-- from 18 July).
--
-- A CLAIMED row survives, for the same reason as the surplus-shard delete above: it is the
-- only record that a crawl is still running, and losing it makes the fleet under-count
-- itself. A provider disabled mid-crawl keeps its row for one more tick, until the reap.
DELETE FROM ingest_run_state
WHERE provider <> ALL (sqlc.arg(providers)::text[])
  AND claimed_at IS NULL;

-- name: ClaimDueHeavyRuns :many
-- Take up to max_runs due runs, exactly once each, from the HEAVY pool only. See
-- ClaimDueLightRuns for the sibling that claims from the other pool: the scheduler calls
-- both every tick, each against its own budget (ingestsched.DefaultHeavyCap /
-- ingestsched.DefaultCap - DefaultHeavyCap), so a burst of long sharded crawls can never
-- crowd the short tail out of the fleet the way freehire-ops' scripts/host2/ingest-slot.sh's own HEAVY_SLOTS
-- split exists to prevent for the flock semaphore this scheduler replaces.
--
-- A provider is heavy when it is explicitly flagged (ingest_schedule.heavy) or SHARDED —
-- more than one row in ingest_run_state for it. The two are ORed here exactly as
-- ingestsched.Settings.IsHeavy ORs them in Go: every sharded family (workday, eightfold,
-- oracle, paylocity, join, dayforce, workstream, adp, adpmyjobs) is heavy through the shard
-- arm alone, and the flag exists for a curator to place a future single-shard-but-costly
-- provider in this pool without sharding it.
--
-- A provider whose shard LAYOUT is changing launches nothing: its rows must be exactly
-- 1..ingest_schedule.shards and every run in flight must have been claimed under that count
-- (one with no recorded count counts as matching). The wait ends with the run, at most its
-- timeout, once its claim is released and a reconcile has fixed the rows. Launching earlier
-- would split the provider by a count another run does not share:
--   - lowering 3 shards to 1 keeps a claimed shard 3's row until its run ends, so shard 1
--     would start as `--shard=1/2`, leaving the missing shard's companies uncrawled for a
--     cadence, and the retired row, released and due, would start as `3/2`, which cmd/ingest
--     rejects;
--   - raising 1 shard to 3 with the whole-provider run in flight would start shards 2 and 3
--     over companies that run already holds.
--
-- Otherwise identical to ClaimDueLightRuns and to the single query both replace: the CTE
-- resolves cadence/timeout through the same LEFT JOIN and defaults the listing uses, so a
-- claim can never disagree with the report; FOR UPDATE ... SKIP LOCKED is what makes two
-- overlapping scheduler ticks safe, `OF rs` naming only the run-state table since FOR
-- UPDATE may not apply to the nullable side of an outer join; a row is claimable when due
-- and unclaimed, or when its claim has outlived the provider's timeout plus grace — a
-- scheduler killed between claiming and launching, and a run systemd killed at its
-- timeout, both recover through that arm with no operator; and next_due_at advances to
-- now() + cadence, not to next_due_at + cadence, so a 40-minute crawl cannot halve its own
-- frequency and a six-hour outage owes exactly one run rather than a stampede of six.
WITH candidate AS (
    SELECT rs.provider,
           rs.shard,
           -- The shard COUNT is how many run-state rows the provider has, not
           -- ingest_schedule.shards. Reconcile creates exactly one row per shard, so the
           -- rows ARE the count; reading it from the override table instead would be a
           -- second source for one fact, and the two disagree for any provider whose rows
           -- exist while its override row does not. A subquery rather than a window
           -- function, because FOR UPDATE may not be combined with one. The UPDATE below
           -- stamps it as claimed_shards: it names the run's unit.
           (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider)::int AS shards,
           COALESCE(s.cadence_sec, sqlc.arg(default_cadence_sec)::int) AS cadence_sec,
           COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int) AS timeout_sec
    FROM ingest_run_state rs
    LEFT JOIN ingest_schedule s ON s.provider = rs.provider
    WHERE ((rs.claimed_at IS NULL AND rs.next_due_at <= now())
        OR (rs.claimed_at IS NOT NULL
            AND rs.claimed_at < now() - make_interval(
                    secs => COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int)
                            + sqlc.arg(grace_sec)::int)))
    -- ROLLOUT GATE, removed with the column in task 8.5 of
    -- openspec/changes/ingest-scheduler-in-db. Run state is tracked for every enabled
    -- provider so the stagger and the shadow preview exist from day one; what `managed`
    -- decides is whether the SCHEDULER may launch it, or whether its static timer still
    -- owns it. COALESCE to false: while the column exists, a provider nobody has handed
    -- over is still the static timer's.
    AND COALESCE(s.managed, false)
    -- The heavy-pool gate. See the query's header for what "heavy" means and why it is
    -- read the same way in Go and SQL.
    AND (COALESCE(s.heavy, false)
         OR (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider) > 1)
    -- The layout gate. See the query's header.
    AND (SELECT count(*) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND max(l.shard) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND bool_and(l.claimed_at IS NULL OR l.claimed_shards IS NULL
                             OR l.claimed_shards = COALESCE(s.shards, sqlc.arg(default_shards)::int))
         FROM ingest_run_state l WHERE l.provider = rs.provider)
    ORDER BY rs.next_due_at
    LIMIT sqlc.arg(max_runs)
    FOR UPDATE OF rs SKIP LOCKED
)
UPDATE ingest_run_state rs
SET claimed_at      = now(),
    claimed_shards  = c.shards,
    last_started_at = now(),
    next_due_at     = now() + make_interval(secs => c.cadence_sec)
FROM candidate c
WHERE rs.provider = c.provider AND rs.shard = c.shard
RETURNING rs.provider, rs.shard, c.shards, c.timeout_sec;

-- name: ClaimDueLightRuns :many
-- The LIGHT pool's half of ClaimDueHeavyRuns: identical query, opposite gate. See that
-- query's header for the reasoning shared by both — the predicate, the reclaim arm, the
-- heavy/light split's purpose — and for why sqlc leaves the two written out in full rather
-- than shared.
WITH candidate AS (
    SELECT rs.provider,
           rs.shard,
           (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider)::int AS shards,
           COALESCE(s.cadence_sec, sqlc.arg(default_cadence_sec)::int) AS cadence_sec,
           COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int) AS timeout_sec
    FROM ingest_run_state rs
    LEFT JOIN ingest_schedule s ON s.provider = rs.provider
    WHERE ((rs.claimed_at IS NULL AND rs.next_due_at <= now())
        OR (rs.claimed_at IS NOT NULL
            AND rs.claimed_at < now() - make_interval(
                    secs => COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int)
                            + sqlc.arg(grace_sec)::int)))
    AND COALESCE(s.managed, false)
    -- The light-pool gate: the negation of ClaimDueHeavyRuns's heavy gate, so every due,
    -- managed row is claimed by exactly one of the two queries and never by both.
    AND NOT (COALESCE(s.heavy, false)
             OR (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider) > 1)
    -- The layout gate, as in ClaimDueHeavyRuns.
    AND (SELECT count(*) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND max(l.shard) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND bool_and(l.claimed_at IS NULL OR l.claimed_shards IS NULL
                             OR l.claimed_shards = COALESCE(s.shards, sqlc.arg(default_shards)::int))
         FROM ingest_run_state l WHERE l.provider = rs.provider)
    ORDER BY rs.next_due_at
    LIMIT sqlc.arg(max_runs)
    FOR UPDATE OF rs SKIP LOCKED
)
UPDATE ingest_run_state rs
SET claimed_at      = now(),
    claimed_shards  = c.shards,
    last_started_at = now(),
    next_due_at     = now() + make_interval(secs => c.cadence_sec)
FROM candidate c
WHERE rs.provider = c.provider AND rs.shard = c.shard
RETURNING rs.provider, rs.shard, c.shards, c.timeout_sec;

-- name: RecordRunFinish :exec
-- Store how a run ended and release its claim, so the row is claimable again at its next
-- due time. Clearing claimed_at here is what keeps the reclaim window for genuinely stuck
-- runs rather than for every run that took a while. The shard count the claim recorded goes
-- with it: it describes THAT run, and the next claim stamps its own.
UPDATE ingest_run_state
SET claimed_at       = NULL,
    claimed_shards   = NULL,
    last_finished_at = now(),
    last_exit_code   = sqlc.arg(exit_code)::int,
    last_error       = NULLIF(sqlc.arg(last_error)::text, '')
WHERE provider = sqlc.arg(provider) AND shard = sqlc.arg(shard)::int;

-- name: ListInFlightHeavyRuns :many
-- Every claimed HEAVY-pool run, with what the scheduler needs to ask the service manager
-- about it. See ListInFlightLightRuns for the other pool, and ClaimDueHeavyRuns for what
-- "heavy" means and why the two pools are counted apart: the budget each pool claims
-- against next tick is that pool's own cap minus how many of ITS runs are still going, so a
-- heavy provider running long must never shrink the light tail's own budget, and vice versa.
--
-- Rows, not a count. A transient unit finishes and tells nobody, so claimed_at is set at
-- claim and cleared by nothing until the scheduler reaps: a plain count would include every
-- run that ever succeeded, and the fleet's concurrency cap would fill permanently after
-- Cap launches with every check still green.
--
-- This is what replaces ingest-slot.sh's flock semaphore, HEAVY_SLOTS split included. 279
-- independent timers could not see each other, so the ceiling had to live in a wrapper
-- script; one scheduler can count — but only if it also notices when a run has ended.
--
-- `shards` is the count the run was CLAIMED with (claimed_shards), not a recount of the
-- provider's rows. The reaper builds the run's unit name from it, and a unit systemd has
-- never heard of reads as "ended cleanly", so a count that moved after the launch would
-- name a unit that never existed and release the claim while the crawl still runs. The pool
-- follows the same count, so a run stays in the pool whose budget it was claimed against
-- (ingest_schedule.heavy is still read live). A claimed row WITHOUT a count was claimed by
-- a binary older than the column; the live row count is the best answer for it.
SELECT rs.provider,
       rs.shard,
       run.shards,
       COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int) AS timeout_sec
FROM ingest_run_state rs
LEFT JOIN ingest_schedule s ON s.provider = rs.provider
CROSS JOIN LATERAL (
    SELECT COALESCE(rs.claimed_shards,
                    (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider))::int AS shards
) run
WHERE rs.claimed_at IS NOT NULL
  AND (COALESCE(s.heavy, false) OR run.shards > 1)
ORDER BY rs.claimed_at;

-- name: ListInFlightLightRuns :many
-- The LIGHT pool's half of ListInFlightHeavyRuns: identical query, opposite gate. See that
-- query's header for why the fleet's claimed runs are counted apart by pool, and why the
-- shard count is the one recorded at claim.
SELECT rs.provider,
       rs.shard,
       run.shards,
       COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int) AS timeout_sec
FROM ingest_run_state rs
LEFT JOIN ingest_schedule s ON s.provider = rs.provider
CROSS JOIN LATERAL (
    SELECT COALESCE(rs.claimed_shards,
                    (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider))::int AS shards
) run
WHERE rs.claimed_at IS NOT NULL
  AND NOT (COALESCE(s.heavy, false) OR run.shards > 1)
ORDER BY rs.claimed_at;

-- name: PreviewDueHeavyRuns :many
-- What ClaimDueHeavyRuns WOULD take from the heavy pool, without taking it. Shadow mode's
-- read: the first deployment lands underneath a fleet still driven by the static timers, so
-- a tick that advanced a due time would desynchronise state the real timers know nothing
-- about. See PreviewDueLightRuns for the other pool.
--
-- The predicate is copied from ClaimDueHeavyRuns rather than shared, because sqlc has no
-- way to share one. A divergence between the two would make the shadow run a measurement of
-- something other than what apply mode does, so they are asserted equivalent by an
-- integration test rather than by inspection.
SELECT rs.provider,
       rs.shard,
       (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider)::int AS shards,
       COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int) AS timeout_sec
FROM ingest_run_state rs
LEFT JOIN ingest_schedule s ON s.provider = rs.provider
WHERE ((rs.claimed_at IS NULL AND rs.next_due_at <= now())
    OR (rs.claimed_at IS NOT NULL
        AND rs.claimed_at < now() - make_interval(
                secs => COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int)
                        + sqlc.arg(grace_sec)::int)))
    -- ROLLOUT GATE, removed with the column in task 8.5 of
    -- openspec/changes/ingest-scheduler-in-db. Run state is tracked for every enabled
    -- provider so the stagger and the shadow preview exist from day one; what `managed`
    -- decides is whether the SCHEDULER may launch it, or whether its static timer still
    -- owns it. COALESCE to false: while the column exists, a provider nobody has handed
    -- over is still the static timer's.
    AND COALESCE(s.managed, false)
    AND (COALESCE(s.heavy, false)
         OR (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider) > 1)
    AND (SELECT count(*) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND max(l.shard) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND bool_and(l.claimed_at IS NULL OR l.claimed_shards IS NULL
                             OR l.claimed_shards = COALESCE(s.shards, sqlc.arg(default_shards)::int))
         FROM ingest_run_state l WHERE l.provider = rs.provider)
ORDER BY rs.next_due_at
LIMIT sqlc.arg(max_runs);

-- name: PreviewDueLightRuns :many
-- The LIGHT pool's half of PreviewDueHeavyRuns: identical query, opposite gate, mirroring
-- ClaimDueLightRuns the same way PreviewDueHeavyRuns mirrors ClaimDueHeavyRuns.
SELECT rs.provider,
       rs.shard,
       (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider)::int AS shards,
       COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int) AS timeout_sec
FROM ingest_run_state rs
LEFT JOIN ingest_schedule s ON s.provider = rs.provider
WHERE ((rs.claimed_at IS NULL AND rs.next_due_at <= now())
    OR (rs.claimed_at IS NOT NULL
        AND rs.claimed_at < now() - make_interval(
                secs => COALESCE(s.timeout_sec, sqlc.arg(default_timeout_sec)::int)
                        + sqlc.arg(grace_sec)::int)))
    AND COALESCE(s.managed, false)
    AND NOT (COALESCE(s.heavy, false)
             OR (SELECT count(*) FROM ingest_run_state peer WHERE peer.provider = rs.provider) > 1)
    AND (SELECT count(*) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND max(l.shard) = COALESCE(s.shards, sqlc.arg(default_shards)::int)
                AND bool_and(l.claimed_at IS NULL OR l.claimed_shards IS NULL
                             OR l.claimed_shards = COALESCE(s.shards, sqlc.arg(default_shards)::int))
         FROM ingest_run_state l WHERE l.provider = rs.provider)
ORDER BY rs.next_due_at
LIMIT sqlc.arg(max_runs);

-- name: ReportIngestSchedule :many
-- The whole schedule as an operator reads it: every eligible provider, its override if it
-- has one, and what its runs have actually been doing. Aggregated per provider rather than
-- per shard, because the question this answers is "is anything not running?" and 24
-- paylocity rows would bury the answer.
--
-- shards_in_state is counted from run state rather than read from the override, for the
-- same reason ClaimDueHeavyRuns/ClaimDueLightRuns count it: the rows ARE the shard count,
-- and a report that read the intended number instead would show a healthy 24 while 12 rows
-- existed.
SELECT b.provider,
       s.shards,
       s.cadence_sec,
       s.timeout_sec,
       s.enabled,
       s.disabled_reason,
       s.notes,
       s.managed,
       s.heavy,
       COALESCE(rs.shards_in_state, 0)::int AS shards_in_state,
       COALESCE(rs.in_flight, 0)::int       AS in_flight,
       rs.next_due_at,
       rs.last_finished_at
FROM (SELECT DISTINCT provider FROM boards WHERE status IN ('pending', 'active')) b
LEFT JOIN ingest_schedule s ON s.provider = b.provider
LEFT JOIN (
    SELECT provider,
           count(*)                                        AS shards_in_state,
           count(*) FILTER (WHERE claimed_at IS NOT NULL)  AS in_flight,
           min(next_due_at)::timestamptz                   AS next_due_at,
           max(last_finished_at)::timestamptz              AS last_finished_at
    FROM ingest_run_state
    GROUP BY provider
) rs ON rs.provider = b.provider
ORDER BY b.provider;

-- name: UpsertIngestSchedule :exec
-- Write one provider's override. Every argument is optional: a NULL means "leave this
-- alone" on an existing row and "use the documented default" on a new one, so a curator
-- changing only the shard count does not silently reset the cadence someone measured.
--
-- The CHECK on the table still decides whether the result is legal — disabling without a
-- reason is refused here exactly as it is in psql, which is the point of putting the rule
-- in the schema.
--
-- The "documented default" arrives as an ARGUMENT, not as a literal. It used to be
-- `COALESCE(..., 3600)` here, which made this the THIRD place holding one fact -- beside
-- ingestsched.DefaultCadence and the column's own DEFAULT -- and the three agreed only
-- because nobody had ever moved one. On 2026-09-16 one moved: DefaultCadence went to 2h for
-- the reason freehire#2862 measured, and this literal quietly kept handing every newly
-- written row the hourly ask that had just been shown not to fit. Passing the constants in
-- leaves the column defaults for hand-written psql only, where the schema test pins them to
-- the same constants.
INSERT INTO ingest_schedule (provider, shards, cadence_sec, timeout_sec,
                             enabled, disabled_reason, notes, managed, heavy)
VALUES (sqlc.arg(provider),
        COALESCE(sqlc.narg(shards)::int, sqlc.arg(default_shards)::int),
        COALESCE(sqlc.narg(cadence_sec)::int, sqlc.arg(default_cadence_sec)::int),
        COALESCE(sqlc.narg(timeout_sec)::int, sqlc.arg(default_timeout_sec)::int),
        COALESCE(sqlc.narg(enabled)::boolean, true),
        sqlc.narg(disabled_reason)::text,
        sqlc.narg(notes)::text,
        COALESCE(sqlc.narg(managed)::boolean, false),
        -- No DefaultHeavy argument: unlike shards/cadence/timeout, false IS the documented
        -- default (ingestsched.Settings{} zero value), not a fact duplicated from Go.
        COALESCE(sqlc.narg(heavy)::boolean, false))
ON CONFLICT (provider) DO UPDATE SET
    shards          = COALESCE(sqlc.narg(shards)::int, ingest_schedule.shards),
    cadence_sec     = COALESCE(sqlc.narg(cadence_sec)::int, ingest_schedule.cadence_sec),
    timeout_sec     = COALESCE(sqlc.narg(timeout_sec)::int, ingest_schedule.timeout_sec),
    enabled         = COALESCE(sqlc.narg(enabled)::boolean, ingest_schedule.enabled),
    disabled_reason = COALESCE(sqlc.narg(disabled_reason)::text, ingest_schedule.disabled_reason),
    notes           = COALESCE(sqlc.narg(notes)::text, ingest_schedule.notes),
    managed         = COALESCE(sqlc.narg(managed)::boolean, ingest_schedule.managed),
    heavy           = COALESCE(sqlc.narg(heavy)::boolean, ingest_schedule.heavy),
    updated_at      = now();
