-- Passwordless sign-in: a six-digit code mailed to an address signs into the account that
-- holds it, or creates one when none does.
--
-- user_email_codes cannot hold these codes: it is keyed by user_id, and a sign-up code is
-- issued before any account exists. Keying this table by the lowercased address also keeps
-- the request side free of any account lookup, so neither its answer nor its timing can
-- tell whether the address has an account.
--
-- One row per address is the "at most one outstanding code" rule, as in user_email_codes;
-- codes are bcrypt-hashed by the application. created_at is the resend cooldown's clock.
-- window_started_at/window_sends cap how many codes one address receives per hour, which
-- bounds guessing together with the per-code attempt limit. A spent code is burnt (attempts
-- at the limit), not deleted, so the row keeps both limits; every row is purged an hour after
-- its code expires, by the next issue (expires_at index).
--
-- APPLY BEFORE DEPLOY: the new routes read this table (expansive change).

CREATE TABLE IF NOT EXISTS public.email_sign_in_codes (
    email             text                     PRIMARY KEY,
    code_hash         text                     NOT NULL,
    expires_at        timestamp with time zone NOT NULL,
    -- squawk-ignore prefer-bigint-over-int -- bounded by the attempt limit (5)
    attempts          integer                  NOT NULL DEFAULT 0,
    created_at        timestamp with time zone NOT NULL DEFAULT now(),
    window_started_at timestamp with time zone NOT NULL DEFAULT now(),
    -- squawk-ignore prefer-bigint-over-int -- bounded by the hourly send cap (5)
    window_sends      integer                  NOT NULL DEFAULT 1,
    CONSTRAINT email_sign_in_codes_email_lower CHECK (email = lower(email))
);

CREATE INDEX IF NOT EXISTS email_sign_in_codes_expires_at_idx
    ON public.email_sign_in_codes (expires_at);
