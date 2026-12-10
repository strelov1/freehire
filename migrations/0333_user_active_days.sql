-- One row per account per UTC day on which it made an authenticated request.
--
-- users.last_active_at says only when an account was last seen, and each visit
-- overwrites it, so active users for a past period (DAU, WAU, MAU) and cohort retention
-- cannot be computed from it. Analytics trackers see only visitors who accepted their
-- cookies and never see the mobile app, API keys or MCP clients.
--
-- Cost: the three statements that authenticate a request (session/JWT, API key, OAuth
-- grant) already stamp last_active_at; the stamp now fires on the account's first
-- request of each UTC day, and only that stamp inserts the day's row. Every other
-- request touches neither table. One row per active account per day, primary key only.
--
-- The sign-up day is not inserted here (last_active_at starts at now(), so the stamp
-- skips that day); it is users.created_at. Read user_activity_days, which adds it.
--
-- The day is the UTC calendar day. History starts when this migration is applied;
-- earlier days are not backfilled, because last_active_at holds only the latest day.
-- Today is: an account the previous binary already stamped today would otherwise not be
-- stamped (so not recorded) again until tomorrow.
--
-- Apply before deploying the queries that write it.
CREATE TABLE IF NOT EXISTS user_active_days (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day     date   NOT NULL,
    PRIMARY KEY (user_id, day)
);

INSERT INTO user_active_days (user_id, day)
SELECT id, (now() AT TIME ZONE 'UTC')::date FROM users
WHERE last_active_at >= date_trunc('day', now(), 'UTC') AND banned_at IS NULL
ON CONFLICT DO NOTHING;

COMMENT ON TABLE user_active_days IS
    'Accounts active per UTC day, written on the first authenticated request of the day. Sign-up days are in users.created_at; query user_activity_days.';

-- Every active day, sign-up days included: the source for DAU/WAU/MAU and retention.
CREATE OR REPLACE VIEW user_activity_days AS
SELECT user_id, day FROM user_active_days
UNION
SELECT id, (created_at AT TIME ZONE 'UTC')::date FROM users;
