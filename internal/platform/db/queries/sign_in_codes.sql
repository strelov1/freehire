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

-- name: DeleteSignInCode :exec
-- Spend the code once it signed in. Idempotent.
DELETE FROM email_sign_in_codes
WHERE email = $1;

-- name: PurgeStaleSignInCodes :exec
-- Drop rows of addresses that never used their code, once their code has expired and their
-- hourly send window has ended; called by the next issue, so the table needs no sweeper.
DELETE FROM email_sign_in_codes
WHERE expires_at < $1;
