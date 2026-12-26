//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The first authenticated request of an account's UTC day records the day in
// user_active_days, whichever credential carried it: a session, an API key or an OAuth
// grant. The insert rides on the last_active_at stamp, so later requests that day write
// nothing, and the sign-up day comes from users.created_at through user_activity_days.
//
// Each subtest authenticates and counts inside one transaction, so both read the same
// now() and the check cannot straddle UTC midnight.
func TestAuthenticationRecordsActiveDay(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()

	inTx := func(t *testing.T) (*Queries, func(uid int64) int) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		t.Cleanup(func() { _ = tx.Rollback(ctx) })
		days := func(uid int64) int {
			t.Helper()
			var n int
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM user_active_days WHERE user_id = $1 AND day = (now() AT TIME ZONE 'UTC')::date`,
				uid).Scan(&n); err != nil {
				t.Fatalf("count active days: %v", err)
			}
			return n
		}
		return New(tx), days
	}
	// lastSeenYesterday makes the next request the account's first of the day; returns
	// its session generation.
	lastSeenYesterday := func(t *testing.T, uid int64) int32 {
		t.Helper()
		var v int32
		if err := pool.QueryRow(ctx,
			`UPDATE users SET last_active_at = now() - interval '1 day' WHERE id = $1 RETURNING token_version`,
			uid).Scan(&v); err != nil {
			t.Fatalf("set last_active_at: %v", err)
		}
		return v
	}

	t.Run("session: the first request of the day writes one row, later ones nothing", func(t *testing.T) {
		uid := insertUser(t, pool, "active-session@example.test")
		v := lastSeenYesterday(t, uid)
		q, days := inTx(t)
		for range 3 {
			if _, err := q.ResolveSessionVersion(ctx, ResolveSessionVersionParams{ID: uid, PresentedVersion: v}); err != nil {
				t.Fatalf("ResolveSessionVersion: %v", err)
			}
		}
		if got := days(uid); got != 1 {
			t.Errorf("active days = %d, want 1", got)
		}
	})

	t.Run("sign-in records the day too", func(t *testing.T) {
		uid := insertUser(t, pool, "active-signin@example.test")
		lastSeenYesterday(t, uid)
		q, days := inTx(t)
		if _, err := q.GetUserTokenVersion(ctx, uid); err != nil {
			t.Fatalf("GetUserTokenVersion: %v", err)
		}
		if got := days(uid); got != 1 {
			t.Errorf("active days = %d, want 1", got)
		}
	})

	t.Run("a banned account records nothing", func(t *testing.T) {
		uid := insertUser(t, pool, "active-banned@example.test")
		v := lastSeenYesterday(t, uid)
		if _, err := pool.Exec(ctx, `UPDATE users SET banned_at = now(), ban_reason = 'spam' WHERE id = $1`, uid); err != nil {
			t.Fatalf("ban: %v", err)
		}
		q, days := inTx(t)
		_, _ = q.ResolveSessionVersion(ctx, ResolveSessionVersionParams{ID: uid, PresentedVersion: v})
		if got := days(uid); got != 0 {
			t.Errorf("active days = %d, want 0", got)
		}
	})

	t.Run("a revoked session is refused and records nothing", func(t *testing.T) {
		uid := insertUser(t, pool, "active-revoked@example.test")
		stale := lastSeenYesterday(t, uid)
		q, days := inTx(t)
		current, err := q.BumpUserTokenVersion(ctx, uid)
		if err != nil {
			t.Fatalf("BumpUserTokenVersion: %v", err)
		}
		got, err := q.ResolveSessionVersion(ctx, ResolveSessionVersionParams{ID: uid, PresentedVersion: stale})
		if err != nil {
			t.Fatalf("ResolveSessionVersion: %v", err)
		}
		if got != current {
			t.Errorf("generation = %d, want %d (so the caller refuses the stale token)", got, current)
		}
		if n := days(uid); n != 0 {
			t.Errorf("active days = %d, want 0", n)
		}
	})

	t.Run("the sign-up day counts through user_activity_days", func(t *testing.T) {
		uid := insertUser(t, pool, "active-new@example.test")
		q, days := inTx(t)
		// Sign up on the transaction's now(), so midnight cannot fall between the two.
		var v int32
		if err := q.db.QueryRow(ctx,
			`UPDATE users SET created_at = now(), last_active_at = now() WHERE id = $1 RETURNING token_version`,
			uid).Scan(&v); err != nil {
			t.Fatalf("sign up: %v", err)
		}
		if _, err := q.ResolveSessionVersion(ctx, ResolveSessionVersionParams{ID: uid, PresentedVersion: v}); err != nil {
			t.Fatalf("ResolveSessionVersion: %v", err)
		}
		if got := days(uid); got != 0 {
			t.Errorf("table rows = %d, want 0: the stamp skips the sign-up day", got)
		}
		var n int
		if err := q.db.QueryRow(ctx,
			`SELECT count(*) FROM user_activity_days WHERE user_id = $1 AND day = (SELECT (created_at AT TIME ZONE 'UTC')::date FROM users WHERE id = $1)`,
			uid).Scan(&n); err != nil {
			t.Fatalf("view: %v", err)
		}
		if n != 1 {
			t.Errorf("view rows for the sign-up day = %d, want 1", n)
		}
	})

	t.Run("API key", func(t *testing.T) {
		uid := testdb.VerifiedUser(t, pool, "active-key@example.test")
		lastSeenYesterday(t, uid)
		q, days := inTx(t)
		if _, err := q.CreateAPIKey(ctx, CreateAPIKeyParams{UserID: uid, Name: "cli", TokenHash: "active-hash", TokenPrefix: "fhk_ad", Scope: "full"}); err != nil {
			t.Fatalf("CreateAPIKey: %v", err)
		}
		for range 2 {
			if _, err := q.AuthenticateAPIKey(ctx, "active-hash"); err != nil {
				t.Fatalf("AuthenticateAPIKey: %v", err)
			}
		}
		if got := days(uid); got != 1 {
			t.Errorf("active days = %d, want 1", got)
		}
	})

	t.Run("OAuth grant", func(t *testing.T) {
		uid := insertUser(t, pool, "active-oauth@example.test")
		v := lastSeenYesterday(t, uid)
		q, days := inTx(t)
		if _, err := q.RegisterOAuthClient(ctx, RegisterOAuthClientParams{
			ClientID: "active-client", ClientName: "Test", RedirectUris: []string{"http://127.0.0.1:9999/cb"},
		}); err != nil {
			t.Fatalf("RegisterOAuthClient: %v", err)
		}
		if _, err := q.CreateOAuthGrant(ctx, CreateOAuthGrantParams{
			UserID: uid, ClientID: "active-client", AccessTokenHash: "active-token", IssuedTokenVersion: v,
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
		}); err != nil {
			t.Fatalf("CreateOAuthGrant: %v", err)
		}
		for range 2 {
			if _, err := q.AuthenticateOAuthGrant(ctx, AuthenticateOAuthGrantParams{AccessTokenHash: "active-token"}); err != nil {
				t.Fatalf("AuthenticateOAuthGrant: %v", err)
			}
		}
		if got := days(uid); got != 1 {
			t.Errorf("active days = %d, want 1", got)
		}
	})
}
