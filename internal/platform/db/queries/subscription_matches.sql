-- name: ClaimSubscriptionMatches :many
-- Lease pending, live matches for active subscriptions by stamping claimed_at,
-- AT MOST per_subscription of them per subscription, so one busy subscription cannot
-- starve the rest. FOR UPDATE OF the match rows with SKIP LOCKED lets overlapping passes
-- take disjoint rows so a digest is sent at most once; the lease predicate reclaims rows
-- whose sender died (stale claimed_at), so no separate reaper is needed. The digest is
-- sent OUTSIDE this claim's transaction, so no network call is held inside a row lock.
--
-- The per-subscription cap is the whole point. This used to be one flat
-- `ORDER BY subscription_id, matched_at LIMIT batch_size` over every pending row, which
-- reads as "oldest first" but is really "lowest subscription id first": a subscription
-- whose filter matches most of the catalogue fills the batch every pass and every
-- higher id is never reached. Measured on prod 2026-09-04 — one subscription with an
-- EMPTY query held 248k pending matches, the queue was 1.14M deep, and subscriptions
-- above it had attempts=0 since the day they were created. Nothing was broken; they were
-- simply never in a batch.
--
-- A LATERAL per subscription, rather than a window function, because FOR UPDATE cannot
-- be used with window functions — and the row lock is what makes concurrent passes safe.
--
-- NEWEST first within the subscription, and matched_at is returned so the caller knows
-- where the claim stopped. A digest carries what fits and COUNTS the rest (see
-- CountCoveredMatches / MarkCoveredMatchesNotified), so what fits has to be the freshest.
-- This used to be oldest first, and a `daily` subscription matching more than one digest
-- holds a day never caught up: it mailed the oldest 200 every morning, three weeks behind
-- (subscription 256 on 2026-10-22 was being sent matches from 2026-10-01).
--
-- Stale matches are not filtered here: ExpireStaleSubscriptionMatches runs first in every
-- pass and takes them out of the pending set, so the predicate stays the plain pending one
-- the partial index subscription_matches_pending_matched_idx is built on.
WITH claimable AS (
    SELECT m.subscription_id, m.job_id, s.user_id, s.channel, pl.last_sent AS person_last_sent_at
    FROM subscriptions s
    JOIN saved_searches ss ON ss.id = s.saved_search_id
    JOIN users u ON u.id = s.user_id
    -- Joined BEFORE the lateral so the interval gate below references only relations
    -- that exist under it: the planner then applies the gate at this join, and the
    -- lateral's FOR UPDATE never locks a non-due subscription's rows only for them to
    -- be filtered out afterwards.
    LEFT JOIN notification_settings ns ON ns.user_id = s.user_id
    -- When this person was last written to on this channel: the newest stamp among
    -- their active subscriptions on it (a sent message stamps every subscription it
    -- carried). A webhook keeps its own. Returned too, because the Go side times a
    -- `daily` message by it — the claimed subscriptions alone would read a brand-new
    -- alert as "never sent today" and mail a second digest the same day.
    CROSS JOIN LATERAL (
        SELECT max(o.last_digest_sent_at) AS last_sent
        FROM subscriptions o
        WHERE o.user_id = s.user_id AND o.channel = s.channel AND o.active
          AND (s.channel <> 'webhook' OR o.id = s.id)
    ) pl
    CROSS JOIN LATERAL (
        SELECT mm.subscription_id, mm.job_id
        FROM subscription_matches mm
        WHERE mm.subscription_id = s.id
          AND mm.notified_at IS NULL
          AND mm.failed_at IS NULL
          AND mm.expired_at IS NULL
          AND mm.query_revision = ss.query_revision
          AND (mm.claimed_at IS NULL
               OR mm.claimed_at < now() - make_interval(secs => sqlc.arg(lease_seconds)::int))
        ORDER BY mm.matched_at DESC, mm.job_id DESC
        LIMIT sqlc.arg(per_subscription)
        FOR UPDATE SKIP LOCKED
    ) m
    WHERE s.active
      -- Only the subscriptions the caller found deliverable NOW (ListDeliveryCandidates run
      -- through notify's deliveryHold). Without it a daily digest before its time, quiet
      -- hours or an unlinked channel were claimed and released again on every pass, one
      -- UPDATE pair per pending match.
      AND s.id = ANY(sqlc.arg(subscription_ids)::bigint[])
      -- The account-wide "job alerts by email" switch, the same gate ListActiveSubscriptions
      -- applies when matches are recorded. Recording alone is not enough: matches recorded
      -- BEFORE an opt-out (an RFC 8058 one-click unsubscribe) are still pending, and without
      -- this predicate the next digest mails them to a user who has just unsubscribed. They
      -- stay unclaimed and age out through ExpireStaleSubscriptionMatches. Email only: the
      -- switch does not govern Telegram, push or webhook.
      AND (s.channel <> 'email' OR COALESCE(ns.alerts_email_enabled, true))
      -- An 'interval' subscription (no settings row reads as 'daily' since migration
      -- 0246; the interval default is one hour) is claimed only once its interval has elapsed since the last digest. The
      -- gate lives HERE rather than beside the quiet-hours check in deliverMessage because a
      -- subscription that is not due would otherwise be claimed and released on every
      -- five-minute pass: measured on prod 2026-11-04 at ~23k matches an hour, that is
      -- ~12 lease-and-release writes per pending match for nothing. This predicate is the
      -- only definition of "interval elapsed" — the Go side does not repeat it. The
      -- defaults must agree with GetSubscriptionForDelivery's COALESCE and the column
      -- defaults (migrations 0233, 0246).
      --
      -- The interval is the PERSON's, per channel, not each subscription's: the caller
      -- sends one message per (user, channel) carrying every due subscription, and
      -- stamps all of them, so the newest stamp among a person's subscriptions on the
      -- channel is when they were last written to. Gating each subscription on its own
      -- stamp let a user with seven alerts receive seven mails an hour (2026-11-05:
      -- 15 users over 24 a day, one at 59). Measuring the group also keeps a NEW
      -- subscription (no stamp yet) from firing on its own between the hourly mails.
      -- A webhook is sent one subscription at a time (its receiver is a program reading
      -- one saved search), so it keeps its own stamp.
      --
      -- The frequency is the EFFECTIVE one (see ListActiveSubscriptions): a Free account is
      -- daily, which Go times before the claim, so an interval preference that outlived its
      -- entitlement is not gated here and cannot be claimed hourly.
      AND ((CASE WHEN s.channel = 'webhook'
                      OR COALESCE(u.pro_until > now(), false) OR COALESCE(u.ultra_until > now(), false)
                 THEN COALESCE(ns.digest_frequency, 'daily') ELSE 'daily' END) <> 'interval'
           OR COALESCE(pl.last_sent, '-infinity')
              <= now() - make_interval(hours => COALESCE(ns.digest_interval_hours, 1)::int))
    -- A backstop, not the working bound: per_subscription x active subscriptions is what
    -- a pass normally claims. This only caps a pathological subscription count.
    LIMIT sqlc.arg(batch_size)
)
UPDATE subscription_matches m
SET claimed_at = now()
FROM claimable c
WHERE m.subscription_id = c.subscription_id AND m.job_id = c.job_id
RETURNING m.subscription_id, m.job_id, m.matched_at, c.user_id, c.channel, c.person_last_sent_at::timestamptz AS person_last_sent_at;

-- name: ExpireStaleSubscriptionMatches :one
-- Take the STALE matches out of one window of the pending set by stamping expired_at: a
-- match older than the freshness window, or one whose job has closed. A stale match is
-- never delivered — nobody wants a three-week-old posting announced as new, least of all
-- one that has already closed — and it is neither notified (nobody was told) nor failed
-- (nothing was attempted), so it gets a terminal state of its own (migration 0193).
--
-- This is what bounds the pending set for a subscription that cannot be delivered at all
-- (push with no device, an unlinked Telegram chat, a disabled webhook): its matches used
-- to wait forever, and a user who relinked would have been sent the OLDEST 200 of them.
--
-- The window is the next scan_rows pending matches after the caller's cursor, in
-- subscription_matches_pending_matched_idx order (job_id breaks the ties a single
-- RecordSubscriptionMatches batch writes into matched_at). The caller walks the set once,
-- window by window, passing back the last key this returns. It used to take "the first
-- batch_size stale matches" instead, and with ~9M pending rows and tens of thousands stale
-- every batch re-read the same non-stale prefix of the index and its jobs from the start:
-- a pass read the set once per batch, gigabytes from disk, rather than once.
--
-- Each statement is short and locks only the stale rows of its window. A match currently
-- leased by another pass is left to that pass, and SKIP LOCKED steps over one being
-- claimed now; the lease is checked again on the locked row.
WITH scanned AS (
    SELECT m.subscription_id, m.job_id, m.matched_at, m.claimed_at, m.query_revision
    FROM subscription_matches m
    WHERE m.notified_at IS NULL
      AND m.failed_at IS NULL
      AND m.expired_at IS NULL
      AND (m.subscription_id, m.matched_at, m.job_id)
          > (sqlc.arg(after_subscription_id)::bigint, sqlc.arg(after_matched_at)::timestamptz, sqlc.arg(after_job_id)::bigint)
    ORDER BY m.subscription_id, m.matched_at, m.job_id
    LIMIT sqlc.arg(scan_rows)
),
-- "The job has closed" is asked of jobs_open_id_idx (open jobs only) rather than of the jobs
-- heap: an index-only probe instead of a random heap read per pending match, which is most of
-- what a window costs. A job that is gone altogether is no longer open either.
candidates AS (
    SELECT w.subscription_id, w.job_id
    FROM scanned w
    JOIN subscriptions s ON s.id = w.subscription_id
    JOIN saved_searches ss ON ss.id = s.saved_search_id
    WHERE (w.claimed_at IS NULL
           OR w.claimed_at < now() - make_interval(secs => sqlc.arg(lease_seconds)::int))
      AND (w.matched_at < now() - make_interval(secs => sqlc.arg(freshness_seconds)::int)
           OR w.query_revision <> ss.query_revision
           OR NOT EXISTS (SELECT 1 FROM jobs j WHERE j.id = w.job_id AND j.closed_at IS NULL))
),
-- The whole predicate again, on the locked row: PostgreSQL re-evaluates it against the
-- latest version of a row that changed after the scan, so a match a recording refreshed in
-- between (new revision, new matched_at) is left pending instead of stamped on stale values.
stale AS (
    SELECT m.subscription_id, m.job_id
    FROM subscription_matches m
    JOIN candidates c ON c.subscription_id = m.subscription_id AND c.job_id = m.job_id
    JOIN subscriptions s ON s.id = m.subscription_id
    JOIN saved_searches ss ON ss.id = s.saved_search_id
    WHERE m.notified_at IS NULL
      AND m.failed_at IS NULL
      AND m.expired_at IS NULL
      AND (m.claimed_at IS NULL
           OR m.claimed_at < now() - make_interval(secs => sqlc.arg(lease_seconds)::int))
      AND (m.matched_at < now() - make_interval(secs => sqlc.arg(freshness_seconds)::int)
           OR m.query_revision <> ss.query_revision
           OR NOT EXISTS (
               SELECT 1 FROM jobs j
               WHERE j.id = m.job_id AND j.closed_at IS NULL))
    FOR UPDATE OF m SKIP LOCKED
),
expired AS (
    UPDATE subscription_matches m
    SET expired_at = now()
    FROM stale s
    WHERE m.subscription_id = s.subscription_id AND m.job_id = s.job_id
    RETURNING 1
),
last_key AS (
    SELECT subscription_id, matched_at, job_id
    FROM scanned
    ORDER BY subscription_id DESC, matched_at DESC, job_id DESC
    LIMIT 1
)
SELECT
    (SELECT count(*) FROM scanned)::bigint AS scanned,
    (SELECT count(*) FROM expired)::bigint AS expired,
    COALESCE((SELECT subscription_id FROM last_key), 0)::bigint AS last_subscription_id,
    COALESCE((SELECT matched_at FROM last_key), '-infinity')::timestamptz AS last_matched_at,
    COALESCE((SELECT job_id FROM last_key), 0)::bigint AS last_job_id;

-- name: CountCoveredMatches :one
-- How many pending matches a digest will COVER without carrying: the subscription's
-- pending matches strictly older than the oldest one the claim took. The claim reads
-- newest first, so these are exactly the ones that did not fit; the digest counts them in
-- its Total and its "and N more" tail, and MarkCoveredMatchesNotified stamps the same set
-- once the digest has gone out. The two statements share this predicate and must keep
-- sharing it, or the digest would announce one number and retire another.
--
-- (matched_at, job_id) as a row comparison because one RecordSubscriptionMatches batch
-- stamps every row it writes with the same now(): matched_at alone ties constantly.
--
-- Deliberately NO lease predicate. A lease is measured against now(), and the send sits
-- between the count and the mark, so a lease lapsing during a slow send would let the
-- mark retire a row the count left out. Without it the two read the same set; a row
-- another (overlapping, hand-run) pass happens to hold is counted here and delivered
-- there, which is a repeat, not a lie.
SELECT count(*)
FROM subscription_matches m
JOIN subscriptions s ON s.id = m.subscription_id
JOIN saved_searches ss ON ss.id = s.saved_search_id
WHERE m.subscription_id = sqlc.arg(subscription_id)
  AND m.notified_at IS NULL
  AND m.failed_at IS NULL
  AND m.expired_at IS NULL
  AND m.query_revision = ss.query_revision
  AND (m.matched_at, m.job_id) < (sqlc.arg(before_matched_at)::timestamptz, sqlc.arg(before_job_id)::bigint);

-- name: MarkCoveredMatchesNotified :execrows
-- Stamp notified_at on the matches a delivered digest counted without carrying — the set
-- CountCoveredMatches measured before the send, under the same predicate. notified_at is
-- honest here: the digest the person received announced these postings in its count and
-- linked to the saved search that lists them. Re-queuing them instead is what kept a
-- busy `daily` subscription mailing the same backlog, oldest first, day after day.
UPDATE subscription_matches m
SET notified_at = now()
FROM subscriptions s, saved_searches ss
WHERE s.id = m.subscription_id
  AND ss.id = s.saved_search_id
  AND m.subscription_id = sqlc.arg(subscription_id)
  AND m.notified_at IS NULL
  AND m.failed_at IS NULL
  AND m.expired_at IS NULL
  AND m.query_revision = ss.query_revision
  AND (m.matched_at, m.job_id) < (sqlc.arg(before_matched_at)::timestamptz, sqlc.arg(before_job_id)::bigint);

-- name: SweepUnlistedJobMatches :one
-- Delete the ledger rows of postings that left the listing at least grace_seconds ago and
-- have not come back. The departures come from job_changes (0264), read in id order after
-- the sweep's cursor in job_change_cursors, so the work follows the closings rather than the
-- size of the ledger. cmd/sweep-subscription-matches runs it in a loop
-- (notify.SweepUnlistedMatches); docs/agents/notifications/ledger.md has the reasoning.
--
-- Why such a row can go: the ledger exists so a re-scan of the newest postings does not
-- record one twice, and the matcher only ever sees listed postings. Every search it runs is
-- filtered to open, canonical ones (search.withOpenJobs), and a private posting is never
-- indexed. The caller's grace is at least notify's freshness window and a day: by then
-- expiry has taken a departed posting's undelivered matches out of the pending set, and a
-- send of one has finished, so what is left is history. The one fact in it that is still
-- read, when a subscription last delivered, is kept: the newest notified_at among the
-- deleted rows goes to subscription_swept_deliveries per subscription, in this same
-- statement, for ListSubscriptionDeliveryStats. A failed row stays, as the dead-letter
-- record an operator reads (attempts, failed_at, last_error).
--
-- One statement reads the next scan_entries entries after the cursor and keeps the prefix
-- older than the grace period. A 'closed' entry in it counts when it is still the posting's
-- latest (entries for one posting alternate, so a later one means it came back) and the
-- jobs row agrees that it is not listed. It reads at most max_rows of those postings' rows
-- and deletes them, except a row still leased to an in-flight send. The cursor moves past
-- the window only when it is finished:
--   - full_batch: max_rows rows were read, so the postings may have more; the next
--     statement reads the same window again, and a posting with many rows is drained in
--     several short statements, never skipped;
--   - held: a row was left to a send (leased now, or taken between this statement's
--     snapshot and its delete); the cursor stays so a later run can delete it once the
--     lease is over, and the caller stops for this run.
--
-- A plain DELETE, not SKIP LOCKED: a row stepped over would be left behind the cursor.
WITH pos AS (
    SELECT COALESCE(
        (SELECT c.after_id FROM job_change_cursors c WHERE c.reader = 'sweep-subscription-matches'),
        0)::bigint AS after_id
),
scanned AS MATERIALIZED (
    SELECT e.id, e.job_id, e.kind, e.at
    FROM job_changes e
    WHERE e.id > (SELECT after_id FROM pos)
    ORDER BY e.id
    LIMIT sqlc.arg(scan_entries)::int
),
-- at follows id closely but not exactly, so the prefix ends at the first entry inside the
-- grace period, and everything from it on waits for a later run.
ripe AS MATERIALIZED (
    SELECT s.id, s.job_id, s.kind
    FROM scanned s
    WHERE s.id < COALESCE(
        (SELECT min(f.id) FROM scanned f
         WHERE f.at > now() - make_interval(secs => sqlc.arg(grace_seconds)::int)),
        9223372036854775807)
),
unlisted AS MATERIALIZED (
    SELECT DISTINCT r.job_id
    FROM ripe r
    JOIN jobs j ON j.id = r.job_id
    WHERE r.kind = 'closed'
      AND NOT (j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private)
      AND NOT EXISTS (SELECT 1 FROM job_changes l WHERE l.job_id = r.job_id AND l.id > r.id)
),
batch AS MATERIALIZED (
    SELECT m.subscription_id, m.job_id,
           (m.notified_at IS NULL AND m.expired_at IS NULL
            AND m.claimed_at IS NOT NULL
            AND m.claimed_at >= now() - make_interval(secs => sqlc.arg(lease_seconds)::int)) AS leased
    FROM subscription_matches m
    WHERE m.job_id = ANY (ARRAY(SELECT u.job_id FROM unlisted u))
      AND m.failed_at IS NULL
    LIMIT sqlc.arg(max_rows)::int
),
-- The lease and the failure are checked again on the row being deleted: PostgreSQL
-- re-evaluates this WHERE on a row that changed after the snapshot, so a send that took the
-- row in between keeps it.
deleted AS (
    DELETE FROM subscription_matches m
    USING batch b
    WHERE NOT b.leased
      AND m.subscription_id = b.subscription_id
      AND m.job_id = b.job_id
      AND m.failed_at IS NULL
      AND NOT (m.notified_at IS NULL AND m.expired_at IS NULL
               AND m.claimed_at IS NOT NULL
               AND m.claimed_at >= now() - make_interval(secs => sqlc.arg(lease_seconds)::int))
    RETURNING m.subscription_id, m.notified_at
),
-- Committed with the delete or not at all. Only the sweep writes this table, so it waits on
-- no one; a value only moves forward.
kept AS (
    INSERT INTO subscription_swept_deliveries AS k (subscription_id, last_notified_at)
    SELECT d.subscription_id, max(d.notified_at)
    FROM deleted d
    WHERE d.notified_at IS NOT NULL
    GROUP BY d.subscription_id
    ON CONFLICT (subscription_id) DO UPDATE
    SET last_notified_at = EXCLUDED.last_notified_at
    WHERE EXCLUDED.last_notified_at > k.last_notified_at
),
outcome AS (
    SELECT count(*) >= sqlc.arg(max_rows)::int AS full_batch,
           (bool_or(b.leased) IS TRUE
            OR (SELECT count(*) FROM deleted) < count(*) FILTER (WHERE NOT b.leased)) AS held
    FROM batch b
),
moved AS (
    INSERT INTO job_change_cursors AS c (reader, after_id)
    SELECT 'sweep-subscription-matches', max(r.id)
    FROM ripe r
    HAVING count(*) > 0 AND NOT (SELECT o.full_batch OR o.held FROM outcome o)
    ON CONFLICT (reader) DO UPDATE
    SET after_id = GREATEST(c.after_id, EXCLUDED.after_id), updated_at = now()
    RETURNING c.after_id
)
SELECT
    (SELECT count(*) FROM ripe)::bigint AS ripe,
    (SELECT count(*) FROM unlisted)::bigint AS jobs,
    (SELECT count(*) FROM deleted)::bigint AS deleted,
    (SELECT o.full_batch FROM outcome o)::boolean AS full_batch,
    (SELECT o.held FROM outcome o)::boolean AS held,
    COALESCE((SELECT after_id FROM moved), (SELECT after_id FROM pos))::bigint AS after_id;

-- name: DeleteOrphanSweptDeliveries :execrows
-- Remove up to max_rows of the kept delivery times of subscriptions that no longer exist. The
-- table has no foreign key (migration 0354), so deleting an alert or an account leaves its
-- row behind; the sweep runs this at the start of each run, in statements of a bounded size,
-- which also catches a time it kept for a subscription deleted while an earlier one ran.
DELETE FROM subscription_swept_deliveries
WHERE subscription_id IN (
    SELECT w.subscription_id
    FROM subscription_swept_deliveries w
    WHERE NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.id = w.subscription_id)
    LIMIT sqlc.arg(max_rows)
);
