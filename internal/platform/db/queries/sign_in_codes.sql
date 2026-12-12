-- name: LockSignInAddress :exec
-- Serialize every issue and spend for one address for the rest of the transaction. FOR UPDATE
-- alone cannot: it locks nothing when the address has no row yet, so two first requests
-- would both pass the cooldown and both mail a code.
SELECT pg_advisory_xact_lock(hashtextextended('email_sign_in_codes:' || sqlc.arg(email)::text, 0));

-- name: GetSignInCodeForUpdate :one
-- The outstanding passwordless sign-in code for an address, locked for the transaction that
-- issues or spends it. email is the lowercased address.
SELECT code_hash, expires_at, attempts, created_at, window_started_at, window_sends
FROM email_sign_in_codes
WHERE email = $1
FOR UPDATE;

-- name: UpsertSignInCode :exec
-- Issue (or replace) the address's code: a resend overwrites the hash and expiry and resets
-- attempts, so a burnt code never lingers beside a fresh one. created_at is re-stamped for
-- the resend cooldown. window_started_at/window_sends are computed by the caller (the
-- hourly send cap), so the row carries exactly what it decided.
INSERT INTO email_sign_in_codes (email, code_hash, expires_at, window_started_at, window_sends)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (email) DO UPDATE
SET code_hash         = EXCLUDED.code_hash,
    expires_at        = EXCLUDED.expires_at,
    window_started_at = EXCLUDED.window_started_at,
    window_sends      = EXCLUDED.window_sends,
    attempts          = 0,
    created_at        = now();

-- name: BumpSignInCodeAttempts :one
-- Count one wrong guess and return the new total. Atomic, so concurrent guesses cannot
-- share an attempt.
UPDATE email_sign_in_codes
SET attempts = attempts + 1
WHERE email = $1
RETURNING attempts;

-- name: SpendSignInCode :exec
-- Spend the code by burning it (attempts at the ceiling) rather than deleting the row: the
-- row also carries the resend cooldown and the hourly send count, which must outlive the
-- code. The stale-row purge removes it once both have lapsed.
UPDATE email_sign_in_codes
SET attempts = $2
WHERE email = $1;

-- name: PurgeStaleSignInCodes :exec
-- Drop rows whose code expired before $1 (an hour ago): their code and their hourly send
-- window are both over, spent or not. Called by the next issue, so no sweeper is needed.
DELETE FROM email_sign_in_codes
WHERE expires_at < $1;
