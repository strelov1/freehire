-- name: CloseStaleUnsignalledJobs :one
-- Age rule (see job-lifecycle): close open jobs from the sources that carry NO close
-- signal at all — no re-crawl that could stop seeing them, no change feed, and no posting
-- URL a probe could reach a verdict on. Today that is exactly `telegram`, whose stored URL
-- is the post itself and outlives the vacancy (cmd/liveness's unsignalledSources).
--
-- This is the only close that rests on a guess rather than on evidence, which is why it is
-- scoped by an explicit source list the CALLER passes rather than by "everything the sweep
-- misses": a source must be opted in deliberately, so a new adapter can never drift into
-- being closed by age. The caller also owns the window (cutoff = now() - window), the same
-- division of labour the unseen sweep uses.
--
-- The ANY() form fails CLOSED on an empty or nil list: `source = ANY('{}')` is FALSE for
-- every row (and ANY(NULL) is NULL), so a caller that passes nothing closes nothing. That is
-- the exact mirror of SelectOrphanLivenessCandidates, where `<> ALL('{}')` is vacuously TRUE
-- and therefore needs a guard. Do not invert this predicate without restoring one.
--
-- Strictly older than the cutoff, so a row exactly at the boundary survives one more run —
-- under-closing is the correct bias when there is no evidence to appeal to. Idempotent via
-- WHERE closed_at IS NULL: a cron worker runs this repeatedly and closes each row once.
--
-- The removal enqueue rides this statement for the reason CloseUnseenJobs gives, and it was
-- missing here until 2026-09-06: a posting closed by age stayed in the facet index until the
-- next full rebuild, which is how a closed job goes on being served by search.
--
-- :one rather than :execrows because the CTE moves the row count out of the command tag.
-- count(*) over the closed rows is the same int64 the caller already had.
WITH closed AS (
    UPDATE jobs
    SET closed_at     = now(),
        closed_reason = 'expired',
        updated_at    = now()
    WHERE closed_at IS NULL
      AND source = ANY(sqlc.arg(sources)::text[])
      AND COALESCE(posted_at, created_at) < sqlc.arg(cutoff)
    RETURNING id
), queued AS (
    INSERT INTO search_delete_outbox (job_id)
    SELECT id FROM closed
    ON CONFLICT (job_id) DO NOTHING
)
SELECT count(*) FROM closed;

-- name: CloseStaleUnseenUnprobeableJobs :one
-- The same age rule as CloseStaleUnsignalledJobs, for a source that IS re-crawled but
-- whose postings a probe can never judge — whatjobs today, whose stored url is the ad
-- network's own tracking landing page and answers identically whether or not the posting
-- behind it is live (cmd/liveness's expireDespiteRegisteredPrefixes).
--
-- It takes a SECOND clock, and that is the whole point of it being a separate statement.
-- CloseStaleUnsignalledJobs asks only how old a posting is, which is sound for a source
-- nothing re-crawls: last_seen_at there is frozen at ingest, so age is the only fact
-- available. Re-using it for whatjobs closed postings the crawl was still listing twice a
-- day — whatjobs leaves posted_at unset, so the 45-day clock runs from first ingest — and
-- the next crawl reopened each one through UpsertJob. That flap costs a full re-upsert
-- instead of a cheap RefreshUnchangedJob, restamps updated_at (the sitemap's <lastmod>),
-- drops and recomputes the semantic chunks, and mails everyone who applied to it that
-- their posting closed.
--
-- seen_cutoff is what makes the guess honest: only a posting the crawl has ALSO stopped
-- listing for longer than the sweep's own grace window is presumed filled — i.e. one the
-- sweep would already have closed had its company_slug scope been able to reach it. The
-- caller owns both windows, as everywhere else in this family.
--
-- Both predicates fail CLOSED on an empty list and on a NULL cutoff, exactly as the
-- statement above does.
--
-- last_seen_at is job_activity's; locking and freshness recheck: see CloseUnseenJobs.
--
-- Split into hit and cand like CloseUnseenJobsForBoards, and for the same reason: a locking scan
-- cannot be index-only. As one locking scan the planner ANDed a bitmap of every row of these
-- sources (closed ones included) with one of every aged open posting (millions), the bitmap went
-- lossy, and each run re-read ~8 GB of jobs heap on prod. hit, with no lock, walks only these
-- sources' open rows index-only on jobs_source_id_open_cover_idx (migration 0338) and keeps the
-- ones the crawl stopped listing; MATERIALIZED keeps the planner from folding it back. cand reads
-- and locks just those rows, applies the age rule (posted_at is not in the index) and repeats
-- every predicate so the lock's recheck of the latest row version still decides. Keep hit's jobs
-- filter on indexed columns, or every open row of these sources goes back to the heap.
WITH hit AS MATERIALIZED (
    SELECT j.id
    FROM jobs j
    JOIN job_activity a ON a.job_id = j.id
    WHERE j.closed_at IS NULL AND NOT j.is_private
      AND j.source = ANY(sqlc.arg(sources)::text[])
      AND a.last_seen_at < sqlc.arg(seen_cutoff)
), cand AS (
    SELECT j.id
    FROM hit
    JOIN jobs j ON j.id = hit.id
    JOIN job_activity a ON a.job_id = j.id
    WHERE j.closed_at IS NULL AND NOT j.is_private
      AND j.source = ANY(sqlc.arg(sources)::text[])
      AND COALESCE(j.posted_at, j.created_at) < sqlc.arg(cutoff)
      AND a.last_seen_at < sqlc.arg(seen_cutoff)
    ORDER BY j.id
    FOR NO KEY UPDATE OF j, a
), closed AS (
    UPDATE jobs
    SET closed_at     = now(),
        closed_reason = 'expired',
        updated_at    = now()
    FROM cand
    WHERE jobs.id = cand.id AND jobs.closed_at IS NULL
    RETURNING jobs.id
), queued AS (
    INSERT INTO search_delete_outbox (job_id)
    SELECT id FROM closed
    ON CONFLICT (job_id) DO NOTHING
)
SELECT count(*) FROM closed;

-- name: SelectOrphanLivenessCandidates :many
-- Orphan-job liveness (probe-orphan-job-liveness): open jobs whose source is NOT a
-- registered ATS board provider — the sources no ingest run re-crawls and the sweep
-- therefore never closes (telegram, habr_career, geekjob, …). The caller passes the
-- ATS provider set from the sources registry; <> ALL excludes them, so a new adapter
-- never silently becomes a probe target. Closed jobs are skipped (already not open), and
-- so is a posting with no outside page (an employer vacancy taking applications on
-- freehire): there is nothing to request, and its employer closes it. last_seen_at rides along
-- for the paced passes' read order (cmd/liveness/paced.go); NULL when no activity row exists.
SELECT j.id, j.source, j.url, j.public_slug, a.last_seen_at, a.liveness_probed_at,
       COALESCE(a.liveness_strikes, 0)::integer AS liveness_strikes
FROM jobs j
LEFT JOIN job_activity a ON a.job_id = j.id
WHERE j.closed_at IS NULL
  AND j.url <> ''
  AND j.source <> ALL(sqlc.arg(ats_providers)::text[]);

-- name: SelectStaleRegisteredCandidates :many
-- Liveness backstop for a registered provider whose ingest sweep cannot reach every open
-- job — see job-lifecycle: CloseUnseenJobs scopes closes to the company_slugs a run
-- actually crawled, so a company that ages out of a recency-budgeted aggregator's crawl
-- window (himalayas pages only its freshest slice) never re-enters that scope and its
-- last posting leaks open forever. Unlike SelectOrphanLivenessCandidates (any job whose
-- source ISN'T swept), this targets specific sources that ARE swept but only jobs the
-- sweep already should have closed by its own 48h window (cmd/ingest's staleAfter) —
-- evidence the sweep is structurally unable to reach them, not a race with it.
-- external_id rides along for sources verified by a per-posting API keyed on it rather
-- than by fetching the stored url (echojobs: see cmd/liveness/echojobs.go).
SELECT j.id, j.source, j.url, j.external_id, j.public_slug, a.last_seen_at, a.liveness_probed_at, a.liveness_strikes
FROM jobs j
JOIN job_activity a ON a.job_id = j.id
WHERE j.closed_at IS NULL
  AND j.source = ANY(sqlc.arg(sources)::text[])
  AND a.last_seen_at < sqlc.arg(cutoff);

-- name: SelectScraplingLivenessCandidates :many
-- cmd/adzuna-liveness's candidates: open postings of one source the crawl has stopped listing.
-- For adzuna "unseen" is not evidence of removal (its feed is far deeper than the crawl's
-- request budget: 157k US it-jobs postings in 14 days, 750 read per run); for wellfound it
-- strands a posting whose company left every role slice the crawl reads, out of the sweep's
-- reach. The source's own page settles both, and that worker reads it.
--
-- ORDER BY random() rather than by age because a live or unanswered probe leaves the row
-- untouched: a fixed order would hand the same rows to every bounded run and never reach the
-- rest. Sampling reaches every row with nothing to store.
SELECT j.id, j.external_id, j.url, j.public_slug, a.liveness_strikes
FROM jobs j
JOIN job_activity a ON a.job_id = j.id
WHERE j.closed_at IS NULL
  AND NOT j.is_private
  AND j.source = sqlc.arg(source)
  AND a.last_seen_at < sqlc.arg(cutoff)
ORDER BY random()
LIMIT sqlc.arg(max_rows);

-- name: ListClosedJobsByReason :many
-- One source's public postings closed for one reason, newest id first, for a repair that asks the
-- source about each again (cmd/adzuna-liveness -reopen). A blocked company's posting is left out:
-- it stays closed whatever its page says. The id bounds keep a page a range scan of
-- (source, id) even once the matches run out.
SELECT j.id, j.external_id, j.url, j.public_slug
FROM jobs j
WHERE j.source = sqlc.arg(source)
  AND j.id >= sqlc.arg(from_id) AND j.id < sqlc.arg(before_id)
  AND j.closed_at IS NOT NULL
  AND j.closed_reason = sqlc.arg(closed_reason)
  AND NOT j.is_private
  AND NOT EXISTS (
      SELECT 1 FROM ingest_company_blocklist b
      WHERE b.company_slug = j.company_slug AND (b.source IS NULL OR b.source = j.source)
  )
ORDER BY j.id DESC
LIMIT sqlc.arg(max_rows);

-- name: MarkLivenessExpired :one
-- Record one expired probe: increment the strike counter and, in the same write,
-- close the job (closed_at) once it reaches the threshold the caller owns — the
-- two-strike grace that absorbs a transient death signal. Returns the new strike
-- count and closed_at so the worker can log the outcome.
--
-- The removal enqueue rides this statement like every other close (see CloseUnseenJobs),
-- gated on the close actually happening: most calls only advance a strike and must queue
-- nothing. The gate reads the rows AS LOCKED below, so it is exact.
--
-- seen_before, when set, is the staleness cutoff the caller selected its candidates by. A
-- probe answers minutes after that read, and a crawl that listed the posting again in between
-- has just proved it live; the verdict was reached on a stale read and must write nothing — no
-- strike, no close, no queued removal — so the statement matches no row (pgx.ErrNoRows). NULL
-- keeps the old behaviour for a caller whose candidates no crawl re-lists.
--
-- Locking and the compare-and-set: see CloseUnseenJobs. `locked` reads the strike count from the
-- LOCKED activity row, the one value every writer keeps current.
--
-- The strike count lives only in job_activity (release B); jobs carries none. The statement still
-- stamps jobs.updated_at on every strike, as it always has, and closes the row once the threshold
-- is reached.
WITH locked AS MATERIALIZED (
    SELECT j.id, j.closed_at, a.liveness_strikes
    FROM jobs j
    JOIN job_activity a ON a.job_id = j.id
    WHERE j.id = sqlc.arg(id)
      AND (sqlc.narg(seen_before)::timestamptz IS NULL OR a.last_seen_at < sqlc.narg(seen_before))
    FOR NO KEY UPDATE OF j, a
), bumped AS (
    UPDATE job_activity a
    SET liveness_strikes = l.liveness_strikes + 1
    FROM locked l
    WHERE a.job_id = l.id
    RETURNING a.job_id, a.liveness_strikes AS strikes,
              (l.closed_at IS NULL AND a.liveness_strikes >= sqlc.arg(threshold)) AS closing
), queued AS (
    INSERT INTO search_delete_outbox (job_id)
    SELECT b.job_id FROM bumped b WHERE b.closing
    ON CONFLICT (job_id) DO NOTHING
)
-- FROM bumped, not FROM locked: the data dependency makes the activity write happen before the jobs
-- write (and before the triggers that jobs write fires), instead of relying on the order Postgres
-- happens to run independent data-modifying CTEs in.
UPDATE jobs
SET -- A close only when `locked` saw the row open: if another mechanism closed it between candidate
    -- selection and this write, its closed_at/closed_reason are the true record of when and why, and
    -- this probe must not overwrite either.
    closed_at = CASE WHEN b.closing THEN now() ELSE jobs.closed_at END,
    closed_reason = CASE WHEN b.closing THEN 'probe_expired' ELSE jobs.closed_reason END,
    updated_at = now()
FROM bumped b
WHERE jobs.id = b.job_id
RETURNING jobs.id, b.strikes AS liveness_strikes, jobs.closed_at;

-- name: TouchLivenessProbes :exec
-- Probe memory for the paced passes' read order: one UPDATE for every posting a pass
-- actually probed this run (Live, Uncertain or Expired; a refused probe does not count).
UPDATE job_activity
SET liveness_probed_at = now()
WHERE job_id = ANY(sqlc.arg(job_ids)::bigint[]);

-- name: ResetLivenessStrikes :exec
-- A healthy (not-expired) probe clears any accumulated strikes, so only CONSECUTIVE
-- expired probes can close a job. Guarded to the non-zero case so probing an
-- already-clean job does not churn the row or lock it. The count is job_activity's, so this
-- writes that row alone: the jobs tuple is neither written nor locked.
UPDATE job_activity
SET liveness_strikes = 0
WHERE job_id = sqlc.arg(id) AND liveness_strikes <> 0;

-- name: RequestLivenessProbe :exec
-- Queues one job for a liveness probe when a visitor opens it. A view of a pending job moves its
-- request to the front of the queue (ClaimLivenessProbeRequests takes the newest) at most once an
-- hour, so there is no write per page view, and a probed job is re-armed only after 6 hours, so a
-- popular posting costs at most four probes a day. The caller owns eligibility. The NOT EXISTS
-- guard keeps a view of a just-queued or recently probed job from touching (locking, WAL-logging)
-- its row; the conflict clause repeats it for a race. A claim's lease outlives the move.
INSERT INTO liveness_probe_requests (job_id)
SELECT @job_id::bigint
WHERE NOT EXISTS (
    SELECT 1 FROM liveness_probe_requests
    WHERE job_id = @job_id
      AND (probed_at >= now() - interval '6 hours'
           OR (probed_at IS NULL AND requested_at >= now() - interval '1 hour'))
)
ON CONFLICT (job_id) DO UPDATE
SET requested_at = now(), probed_at = NULL
WHERE liveness_probe_requests.probed_at < now() - interval '6 hours'
   OR (liveness_probe_requests.probed_at IS NULL
       AND liveness_probe_requests.requested_at < now() - interval '1 hour');


-- name: ClaimLivenessProbeRequests :many
-- Leases the newest pending requests to one `liveness -requested` run for an hour and returns
-- their job ids. Newest first, so a burst of requests does not put what people open now behind a
-- week's backlog. The lease, not probed_at, marks the claim: a run that dies or returns before it
-- probes leaves rows an hour later's run retakes. SKIP LOCKED keeps two claimers apart.
UPDATE liveness_probe_requests
SET claimed_at = now()
WHERE job_id IN (
    SELECT r.job_id
    FROM liveness_probe_requests r
    WHERE r.probed_at IS NULL
      AND (r.claimed_at IS NULL OR r.claimed_at < now() - interval '1 hour')
    ORDER BY r.requested_at DESC
    LIMIT @lim
    FOR UPDATE SKIP LOCKED
)
RETURNING job_id;

-- name: FinishLivenessProbeRequests :exec
-- Ends a -requested run's lease on every job it claimed. The jobs it judged (probed, or dropped
-- as ineligible) are marked probed, which starts the 6-hour cooldown; the ones a pass never
-- reached (`unreached`: cut by its per-run cap, or after a refusal) go straight back to pending.
UPDATE liveness_probe_requests
SET claimed_at = NULL,
    probed_at = CASE WHEN job_id = ANY(@unreached::bigint[]) THEN NULL ELSE now() END
WHERE job_id = ANY(@claimed::bigint[]);

-- name: SelectOpenUnsignalledPostings :many
-- The unsignalled sources' open postings (id, url), for a caller that resolves each url to
-- another source's stored identity offline and looks THAT row up by key (see
-- CloseRelayedPostingsOfClosedTwin). Ids only, not rows to close: the close re-reads every
-- row under its lock. ANY() fails CLOSED on an empty list.
SELECT j.id, j.url
FROM jobs j
WHERE j.closed_at IS NULL
  AND NOT j.is_private
  AND j.source = ANY(sqlc.arg(sources)::text[]);

-- name: LockRelayedPostingsOfClosedTwin :many
-- The FIRST statement of the twin close, in the same transaction as the close. It finds each
-- relay's native twin by its dedup key (source, external_id) — one index lookup per spec on
-- jobs_source_extid_seen_cover_idx, never a normalize_job_url over closed rows, which has no
-- index (0291 dropped it on purpose) and would scan the table once per run — and returns the
-- ids of relays whose twin is closed on EVIDENCE, with their jobs tuples locked FOR NO KEY
-- UPDATE in id order.
--
-- Only the evidence closers count as a twin's verdict — never 'expired', 'ats_covered',
-- 'native_source_pending' or this statement's own 'twin_closed', which are our guesses or
-- catalogue decisions rather than the market saying the vacancy is gone; a relay must not
-- chain onto another relay's close. A twin still OPEN proves nothing either way.
-- 'employer_deleted' counts too: the twin was removed for good.
--
-- One entry per relay, spelled "<relay id>|<twin source>|<twin external id>|<relay url>":
-- sqlc's analyzer rejects a multi-array unnest, and one text[] keeps the statement free of
-- composite types. The url is the REST of the entry after the third separator, so a url
-- carrying a '|' of its own is read whole. An empty list selects and locks nothing.
--
-- The twin is a row of ANOTHER source than the relay's, found by its key: two vacancies from
-- one Telegram post share one url, and a sibling relay closed as moderated or probe_expired
-- must not close the other as twin_closed — a relay never chains onto another relay's close.
--
-- The relay's url is rechecked under its lock against the url the spec was resolved from:
-- the resolution ran in an earlier statement, and a concurrent re-extraction of the post may
-- have rewritten jobs.url since (to a t.me link for several vacancies, say). A row whose url
-- no longer names the closed twin is left alone.
WITH closed_twins AS MATERIALIZED (
    SELECT DISTINCT r.relay_id, r.relay_url, t.id AS twin_id
    FROM unnest(sqlc.arg(relays)::text[]) AS s(spec),
    LATERAL (SELECT split_part(s.spec, '|', 1)::bigint AS relay_id,
                    split_part(s.spec, '|', 2) AS twin_source,
                    split_part(s.spec, '|', 3) AS twin_external_id,
                    regexp_replace(s.spec, '^[^|]*\|[^|]*\|[^|]*\|', '') AS relay_url) AS r
    JOIN jobs relay ON relay.id = r.relay_id
    JOIN jobs t ON t.source = r.twin_source AND t.external_id = r.twin_external_id
    WHERE t.closed_at IS NOT NULL
      AND t.closed_reason IN ('unseen', 'feed_removed', 'probe_expired', 'employer_closed', 'moderated', 'employer_deleted')
      AND t.source <> relay.source
)
SELECT j.id AS relay_id, c.twin_id
FROM jobs j
JOIN closed_twins c ON c.relay_id = j.id
WHERE j.closed_at IS NULL
  AND NOT j.is_private
  AND normalize_job_url(j.url) = normalize_job_url(c.relay_url)
ORDER BY j.id
FOR NO KEY UPDATE OF j;

-- name: CloseRelayedPostingsOfClosedTwin :one
-- Closes relay rows — ids as LockRelayedPostingsOfClosedTwin returned them, in the SAME
-- transaction — whose native row for the same posting was closed by evidence. The twin was
-- found by its dedup key (source, external_id), which the caller resolved from the relay's url
-- offline; see LockRelayedPostingsOfClosedTwin for the key, the twin rule and the locks.
--
-- A relay row is one from an unsignalled source (telegram): no crawl re-visits it, so nothing
-- would ever stop listing it, and its stored url is the vacancy's own page on an ATS a probe
-- cannot read (an SPA shell). The same vacancy is usually also stored under its native source,
-- from the employer's board, and the ordinary unseen sweep closes THAT row correctly; before
-- this the two were unlinked, so the relay outlived the vacancy until the 45-day age guess
-- reached it.
--
-- Only the EVIDENCE closers count as a twin's verdict — never 'expired', 'ats_covered',
-- 'native_source_pending' or this statement's own 'twin_closed', which are our guesses or
-- catalogue decisions rather than the market saying the vacancy is gone; a relay must not
-- chain onto another relay's close. A twin still OPEN proves nothing either way, so the relay
-- is left to its own closers (the age rule stays its backstop).
--
-- The relay of a twin removed for good ('employer_deleted', a scam for one) takes that reason
-- over: a 'twin_closed' page stays up and would go on sending people to the twin's.
--
-- This is the SECOND statement: jobs were locked first (the global lock order), the activity
-- row second, here. Recheck the native twin in this statement's snapshot, so a twin
-- that reopened after the relay was locked cannot close its relay. Never reopens.
--
-- The removal enqueue rides the statement for the reason CloseUnseenJobs gives.
-- :one rather than :execrows because the CTE moves the row count out of the command tag.
WITH cand AS (
    SELECT j.id, twin.closed_reason AS twin_reason
    FROM unnest(sqlc.arg(relay_ids)::bigint[]) WITH ORDINALITY AS u(id, idx)
    JOIN job_activity a ON a.job_id = u.id
    JOIN jobs j ON j.id = u.id
    JOIN jobs twin ON twin.id = (sqlc.arg(twin_ids)::bigint[])[u.idx::integer]
    WHERE j.closed_at IS NULL AND NOT j.is_private
      AND twin.closed_at IS NOT NULL
      AND twin.closed_reason IN ('unseen', 'feed_removed', 'probe_expired', 'employer_closed', 'moderated', 'employer_deleted')
    ORDER BY j.id
    FOR NO KEY UPDATE OF a
), closed AS (
    UPDATE jobs j
    SET closed_at     = now(),
        closed_reason = CASE WHEN c.twin_reason = 'employer_deleted' THEN c.twin_reason ELSE 'twin_closed' END,
        updated_at    = now()
    FROM cand c
    WHERE j.id = c.id AND j.closed_at IS NULL
    RETURNING j.id
), queued AS (
    INSERT INTO search_delete_outbox (job_id)
    SELECT id FROM closed
    ON CONFLICT (job_id) DO NOTHING
)
SELECT count(*) FROM closed;
