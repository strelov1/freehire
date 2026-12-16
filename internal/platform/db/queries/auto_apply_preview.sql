-- name: ClaimAutoApplyPreviewBatch :many
-- Claim a batch of tailored entries that have no resolved answer preview yet, for
-- cmd/auto-apply's own second claim pass (openspec/changes/archive/2026-09-05-auto-apply-review-tracking).
-- Mirrors ClaimAutoApplyBatch in every mechanical respect (FOR UPDATE OF q SKIP LOCKED, the
-- same lease predicate on claimed_at) but a disjoint predicate: review_decision IS NULL here
-- (vs. = 'approved' there), so an entry is never claimable by both queries at once and the
-- two passes can safely share the one claimed_at lease column rather than needing a second.
--
-- Excludes on preview_failed_at, its OWN dead-letter marker (migration 0140) — not the
-- submit pass's failed_at, which a still-unreviewed row can never have set anyway
-- (ClaimAutoApplyBatch only ever claims an approved entry). blocked_at is still shared: a
-- park during preview resolution (a captcha, an unscannable page) predicts the identical
-- outcome the real submission would hit, so there is nothing a retry here would fix either.
--
-- A preview is reclaimed once stale (migration 0337): from an older resolver, or older than
-- the candidate's latest screening or banked answer. The claim drops it, as a retry does, so
-- the refresh records ready_for_review again. The ready notice is deduped per entry.
WITH claimable AS (
    SELECT q.id, q.user_id, q.job_id
    FROM auto_apply_queue q
    WHERE q.tailored_cv_id IS NOT NULL
      AND (q.resolved_preview IS NULL
           OR q.preview_version < sqlc.arg(preview_version)::int
           -- previewed_at is a minute before its claim (SetAutoApplyResolvedPreview); waiting
           -- out that minute keeps the claim's later waves from refreshing it again at once.
           OR (q.previewed_at < now() - interval '2 minutes'
               AND (EXISTS (SELECT 1 FROM screening_answers sa
                            WHERE sa.user_id = q.user_id AND sa.updated_at > q.previewed_at)
                    OR EXISTS (SELECT 1 FROM screening_answer_bank b
                               WHERE b.user_id = q.user_id AND b.updated_at > q.previewed_at))))
      AND q.review_decision IS NULL
      AND q.preview_failed_at IS NULL
      AND q.blocked_at IS NULL
      AND (q.claimed_at IS NULL
           OR q.claimed_at < now() - make_interval(secs => sqlc.arg(lease_seconds)::int))
    ORDER BY q.id
    FOR UPDATE OF q SKIP LOCKED
    LIMIT sqlc.arg(batch_size)
)
UPDATE auto_apply_queue q
SET claimed_at = now(), resolved_preview = NULL
FROM claimable c
JOIN jobs j ON j.id = c.job_id
WHERE q.id = c.id
-- j.countries (ISO 3166-1 alpha-2) rides along for the work-authorization resolver
-- (atsapply.Facts): "Are you authorized to work in [this posting's country]?".
-- q.claimed_at is returned too: it identifies THIS claim, and is what WithdrawAutoApplyEntry
-- fences a withdrawal on.
RETURNING q.id, q.user_id, q.job_id, q.tailored_cv_id, j.source, j.external_id, j.url, j.countries, q.claimed_at;

-- name: RecordAutoApplyPreviewFailure :one
-- RecordAutoApplyFailure's own counterpart for the preview pass, on its own columns
-- (migration 0140). Before this query existed, a transient preview-resolution error (a
-- flaky schema fetch, a browser launch hiccup) called RecordAutoApplyFailure and spent
-- down the SAME attempts/failed_at budget the real ATS submission depends on — a run of
-- bad luck during preview resolution could dead-letter a row that never even reached
-- submission, reported to the candidate as "could not submit after retrying," which never
-- happened. Same shape otherwise: bump attempts, record the error, dead-letter once
-- attempts reach the max, leave the lease in place.
UPDATE auto_apply_queue
SET preview_attempts = preview_attempts + 1,
    last_error        = sqlc.arg(last_error),
    preview_failed_at = CASE
                            WHEN preview_attempts + 1 >= sqlc.arg(max_attempts)::int THEN now()
                            ELSE NULL
                        END
WHERE id = sqlc.arg(id)
  -- Fenced on the claim, as SetAutoApplyResolvedPreview is: pgx.ErrNoRows once reclaimed.
  AND (sqlc.narg(claimed_at)::timestamptz IS NULL OR claimed_at = sqlc.narg(claimed_at))
RETURNING preview_attempts, preview_failed_at;

-- name: SetAutoApplyResolvedPreview :one
-- Persists the answer-preview snapshot cmd/auto-apply's second claim pass computes once
-- tailoring is done (openspec/changes/archive/2026-09-05-auto-apply-review-tracking), so the candidate's review
-- reads an exact, previously-computed snapshot rather than a value approximated or
-- recomputed when they open the drawer. Guarded by review_decision IS NULL, mirroring
-- SetAutoApplyTailoredCV's own guard: a stale or retried pass for an already-decided entry
-- must not overwrite what the candidate already acted on.
--
-- Returns the job's own title/company/slug rather than affected-row-count alone (pgx.ErrNoRows
-- means the guard fired, exactly like SetAutoApplyTailoredCV's own zero-rows case): the
-- caller's "ready for review" notification needs those three columns, and this statement
-- already has the job_id at hand from its own WHERE — a second round trip for exactly what
-- this write already touched would be a query with no reason to exist.
--
-- Also releases the lease (claimed_at = NULL): without this, an approval that lands before
-- the preview claim's own lease expires would sit unclaimed by ClaimAutoApplyBatch for up
-- to AUTO_APPLY_LEASE_SECONDS after nothing is actually still working the row — a stale
-- lease from a claim that already finished successfully, not a live one.
--
-- no_questions (nothing in the preview only the candidate can answer) approves the entry in
-- the same write unless the candidate asked to confirm each one (users.auto_apply_confirm_each)
-- or a connected agent started or retried it (q.person_review_required); auto_approved says
-- which happened, so the caller tells them the matching thing.
WITH updated AS (
    UPDATE auto_apply_queue q
    SET resolved_preview = sqlc.arg(resolved_preview),
        preview_version  = sqlc.arg(preview_version)::int,
        -- The claim time, less a minute: an answer whose transaction began before the claim
        -- and committed after the read carries an earlier updated_at, and must stay newer.
        previewed_at     = COALESCE(q.claimed_at, now()) - interval '1 minute',
        claimed_at       = NULL,
        review_decision  = CASE WHEN sqlc.arg(no_questions)::boolean AND NOT usr.auto_apply_confirm_each AND NOT q.person_review_required THEN 'approved' END,
        reviewed_at      = CASE WHEN sqlc.arg(no_questions)::boolean AND NOT usr.auto_apply_confirm_each AND NOT q.person_review_required THEN now() END
    FROM users usr
    WHERE usr.id = q.user_id AND q.id = sqlc.arg(id) AND q.review_decision IS NULL
      -- Fenced on the claim that computed it: a worker whose lease expired and was reclaimed
      -- writes nothing. NULL skips the fence (tests seeding a preview without a claim).
      AND (sqlc.narg(claimed_at)::timestamptz IS NULL OR q.claimed_at = sqlc.narg(claimed_at))
    RETURNING q.job_id, q.user_id, q.review_decision IS NOT NULL AS auto_approved, q.review_cycle
)
SELECT j.public_slug, j.title, j.company, u.user_id, u.auto_approved::boolean AS auto_approved, u.review_cycle
FROM jobs j
JOIN updated u ON u.job_id = j.id;

