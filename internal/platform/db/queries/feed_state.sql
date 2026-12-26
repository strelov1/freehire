-- name: GetOrInitFeedSeen :one
-- The feed watermark for a (user, source). The first read stores `init_at` (a first visit has
-- no new cards); later reads return the stored value. The no-op DO UPDATE makes RETURNING
-- work on a conflict too, and stays race-safe where INSERT-then-SELECT would not be.
INSERT INTO feed_state (user_id, source, seen_at)
VALUES (sqlc.arg(user_id), sqlc.arg(source), sqlc.arg(init_at)::timestamptz)
ON CONFLICT (user_id, source) DO UPDATE SET seen_at = feed_state.seen_at
RETURNING seen_at;

-- name: AdvanceFeedSeen :exec
-- Move the watermark forward, never back: an older snapshot posted late changes nothing.
UPDATE feed_state SET seen_at = GREATEST(seen_at, sqlc.arg(at)::timestamptz)
 WHERE user_id = sqlc.arg(user_id) AND source = sqlc.arg(source);

-- name: GetFeedSource :one
-- The user's chosen feed source: a saved search id, or NULL for the profile. No row = profile.
SELECT saved_search_id FROM feed_source WHERE user_id = $1;

-- name: SetFeedSource :exec
-- Store the chosen source; a NULL saved_search_id means the profile.
INSERT INTO feed_source (user_id, saved_search_id)
VALUES (sqlc.arg(user_id), sqlc.narg(saved_search_id))
ON CONFLICT (user_id) DO UPDATE SET saved_search_id = EXCLUDED.saved_search_id;
