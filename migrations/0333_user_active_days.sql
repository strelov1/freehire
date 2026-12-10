-- One row per account per UTC day on which it made an authenticated request.
--
-- users.last_active_at says only when an account was last seen, and each visit
-- overwrites it, so active users for a past period (DAU, WAU, MAU) and cohort retention
-- cannot be computed from it. Analytics trackers see only visitors who accepted their
-- cookies and never see the mobile app, API keys or MCP clients. This table is the
-- complete record: the three statements that authenticate a request (session/JWT,
-- API key, OAuth grant) insert today's row with ON CONFLICT DO NOTHING, so a repeat
-- request on the same day costs one primary-key probe and writes nothing.
--
-- The day is the UTC calendar day. History starts when this migration is applied;
-- nothing is backfilled, because last_active_at holds only the latest day.
--
-- Apply before deploying the queries that write it.
CREATE TABLE IF NOT EXISTS user_active_days (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day     date   NOT NULL,
    PRIMARY KEY (user_id, day)
);

-- Period counts (DAU/WAU/MAU) range over day across all users; user_id in the key lets
-- count(DISTINCT user_id) run as an index-only scan.
CREATE INDEX IF NOT EXISTS user_active_days_day_user_idx ON user_active_days (day, user_id);

COMMENT ON TABLE user_active_days IS
    'Accounts active per UTC day (any authenticated request). Source for DAU/WAU/MAU and retention.';
