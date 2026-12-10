//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Every authenticated request records the account's UTC day in user_active_days, whichever
// credential carried it: a session, an API key or an OAuth grant. The row is written even
// when last_active_at's 24-hour throttle skips its update, so no active day is lost.
func TestAuthenticationRecordsActiveDay(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()

	days := func(uid int64) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx,
			`SELECT count(*) FROM user_active_days WHERE user_id = $1 AND day = (now() AT TIME ZONE 'UTC')::date`,
			uid).Scan(&n); err != nil {
			t.Fatalf("count active days: %v", err)
		}
		return n
	}

	t.Run("session check, repeated the same day, writes one row", func(t *testing.T) {
		uid := insertUser(t, pool, "active-session@example.test")
		// A fresh account: last_active_at is now(), so the throttle skips its update.
		for range 2 {
			if _, err := q.GetUserTokenVersion(ctx, uid); err != nil {
				t.Fatalf("GetUserTokenVersion: %v", err)
			}
		}
		if got := days(uid); got != 1 {
			t.Errorf("active days = %d, want 1", got)
		}
	})

	t.Run("a banned account records nothing", func(t *testing.T) {
		uid := insertUser(t, pool, "active-banned@example.test")
		if _, err := pool.Exec(ctx, `UPDATE users SET banned_at = now(), ban_reason = 'spam' WHERE id = $1`, uid); err != nil {
			t.Fatalf("ban: %v", err)
		}
		_, _ = q.GetUserTokenVersion(ctx, uid)
		if got := days(uid); got != 0 {
			t.Errorf("active days = %d, want 0", got)
		}
	})

	t.Run("API key", func(t *testing.T) {
		uid := seedAPIKeyUser(t, pool, "active-key@example.test")
		if _, err := q.CreateAPIKey(ctx, CreateAPIKeyParams{UserID: uid, Name: "cli", TokenHash: "active-hash", TokenPrefix: "fhk_ad", Scope: "full"}); err != nil {
			t.Fatalf("CreateAPIKey: %v", err)
		}
		if _, err := q.AuthenticateAPIKey(ctx, "active-hash"); err != nil {
			t.Fatalf("AuthenticateAPIKey: %v", err)
		}
		if got := days(uid); got != 1 {
			t.Errorf("active days = %d, want 1", got)
		}
	})

	t.Run("OAuth grant", func(t *testing.T) {
		uid := insertUser(t, pool, "active-oauth@example.test")
		var version int32
		if err := pool.QueryRow(ctx, `SELECT token_version FROM users WHERE id = $1`, uid).Scan(&version); err != nil {
			t.Fatalf("token_version: %v", err)
		}
		if _, err := q.RegisterOAuthClient(ctx, RegisterOAuthClientParams{
			ClientID: "active-client", ClientName: "Test", RedirectUris: []string{"http://127.0.0.1:9999/cb"},
		}); err != nil {
			t.Fatalf("RegisterOAuthClient: %v", err)
		}
		if _, err := q.CreateOAuthGrant(ctx, CreateOAuthGrantParams{
			UserID: uid, ClientID: "active-client", AccessTokenHash: "active-token", IssuedTokenVersion: version,
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
		}); err != nil {
			t.Fatalf("CreateOAuthGrant: %v", err)
		}
		if _, err := q.AuthenticateOAuthGrant(ctx, AuthenticateOAuthGrantParams{AccessTokenHash: "active-token"}); err != nil {
			t.Fatalf("AuthenticateOAuthGrant: %v", err)
		}
		if got := days(uid); got != 1 {
			t.Errorf("active days = %d, want 1", got)
		}
	})
}
