//go:build integration

// Integration tests for the MCP OAuth query semantics — client registration, the
// authorization-code single-use exchange, and the grant's tie to the account's
// session generation (users.token_version) — which are SQL behavior and can only
// be verified against a real Postgres. Run with:
// go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestOAuthClientAndGrantQueries(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()

	alice := testdb.VerifiedUser(t, pool, "oauth-alice@example.test")
	version, err := q.GetUserTokenVersion(ctx, alice)
	if err != nil {
		t.Fatalf("GetUserTokenVersion: %v", err)
	}

	client, err := q.RegisterOAuthClient(ctx, RegisterOAuthClientParams{
		ClientID:     "client-test-1",
		ClientName:   "Test MCP Client",
		RedirectUris: []string{"http://127.0.0.1:9999/callback"},
	})
	if err != nil {
		t.Fatalf("RegisterOAuthClient: %v", err)
	}
	if client.ClientName != "Test MCP Client" {
		t.Errorf("client_name = %q, want %q", client.ClientName, "Test MCP Client")
	}

	t.Run("GetOAuthClient resolves a registered client", func(t *testing.T) {
		got, err := q.GetOAuthClient(ctx, "client-test-1")
		if err != nil {
			t.Fatalf("GetOAuthClient: %v", err)
		}
		if len(got.RedirectUris) != 1 || got.RedirectUris[0] != "http://127.0.0.1:9999/callback" {
			t.Errorf("redirect_uris = %v", got.RedirectUris)
		}
	})

	t.Run("GetOAuthClient on an unknown id returns no row", func(t *testing.T) {
		if _, err := q.GetOAuthClient(ctx, "no-such-client"); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("err = %v, want pgx.ErrNoRows", err)
		}
	})

	t.Run("authorization code is consumed exactly once", func(t *testing.T) {
		const codeHash = "code-hash-1"
		err := q.CreateOAuthAuthorizationCode(ctx, CreateOAuthAuthorizationCodeParams{
			CodeHash:           codeHash,
			ClientID:           "client-test-1",
			UserID:             alice,
			RedirectUri:        "http://127.0.0.1:9999/callback",
			CodeChallenge:      "challenge-1",
			IssuedTokenVersion: pgtype.Int4{Int32: version, Valid: true},
			ExpiresAt:          pgtype.Timestamptz{Time: time.Now().Add(10 * time.Minute), Valid: true},
		})
		if err != nil {
			t.Fatalf("CreateOAuthAuthorizationCode: %v", err)
		}

		row, err := q.ConsumeOAuthAuthorizationCode(ctx, codeHash)
		if err != nil {
			t.Fatalf("ConsumeOAuthAuthorizationCode (first): %v", err)
		}
		if row.UserID != alice || row.ClientID != "client-test-1" || row.CodeChallenge != "challenge-1" {
			t.Errorf("consumed row = %+v", row)
		}

		if _, err := q.ConsumeOAuthAuthorizationCode(ctx, codeHash); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("replayed code err = %v, want pgx.ErrNoRows", err)
		}
	})

	t.Run("an expired authorization code cannot be consumed", func(t *testing.T) {
		const codeHash = "code-hash-expired"
		err := q.CreateOAuthAuthorizationCode(ctx, CreateOAuthAuthorizationCodeParams{
			CodeHash:           codeHash,
			ClientID:           "client-test-1",
			UserID:             alice,
			RedirectUri:        "http://127.0.0.1:9999/callback",
			CodeChallenge:      "challenge-2",
			IssuedTokenVersion: pgtype.Int4{Int32: version, Valid: true},
			ExpiresAt:          pgtype.Timestamptz{Time: time.Now().Add(-time.Minute), Valid: true},
		})
		if err != nil {
			t.Fatalf("CreateOAuthAuthorizationCode: %v", err)
		}
		if _, err := q.ConsumeOAuthAuthorizationCode(ctx, codeHash); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("expired code err = %v, want pgx.ErrNoRows", err)
		}
	})

	t.Run("a grant authenticates while its token version matches, and stops once bumped", func(t *testing.T) {
		version, err := q.GetUserTokenVersion(ctx, alice)
		if err != nil {
			t.Fatalf("GetUserTokenVersion: %v", err)
		}

		grant, err := q.CreateOAuthGrant(ctx, CreateOAuthGrantParams{
			UserID:             alice,
			ClientID:           "client-test-1",
			AccessTokenHash:    "token-hash-1",
			IssuedTokenVersion: version,
			ExpiresAt:          pgtype.Timestamptz{Time: time.Now().Add(30 * 24 * time.Hour), Valid: true},
		})
		if err != nil {
			t.Fatalf("CreateOAuthGrant: %v", err)
		}
		if grant.ID == 0 {
			t.Fatal("grant.ID is zero")
		}

		got, err := q.AuthenticateOAuthGrant(ctx, AuthenticateOAuthGrantParams{AccessTokenHash: "token-hash-1"})
		if err != nil {
			t.Fatalf("AuthenticateOAuthGrant (before bump): %v", err)
		}
		if got.UserID != alice {
			t.Errorf("user id = %d, want %d", got.UserID, alice)
		}

		if _, err := q.BumpUserTokenVersion(ctx, alice); err != nil {
			t.Fatalf("BumpUserTokenVersion: %v", err)
		}

		if _, err := q.AuthenticateOAuthGrant(ctx, AuthenticateOAuthGrantParams{AccessTokenHash: "token-hash-1"}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("after bump, err = %v, want pgx.ErrNoRows", err)
		}
	})

	t.Run("ResolveOAuthGrantIdentity reads the owner's plans, never touches last_used_at, and obeys the same liveness rule", func(t *testing.T) {
		carol := testdb.VerifiedUser(t, pool, "oauth-carol@example.test")
		proUntil := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
		if _, err := pool.Exec(ctx, `UPDATE users SET pro_until_granted = $2 WHERE id = $1`, carol, proUntil); err != nil {
			t.Fatalf("grant pro: %v", err)
		}
		version, err := q.GetUserTokenVersion(ctx, carol)
		if err != nil {
			t.Fatalf("GetUserTokenVersion(carol): %v", err)
		}
		for hash, expires := range map[string]time.Time{
			"token-hash-carol":         time.Now().Add(30 * 24 * time.Hour),
			"token-hash-carol-expired": time.Now().Add(-time.Hour),
		} {
			if _, err := q.CreateOAuthGrant(ctx, CreateOAuthGrantParams{
				UserID: carol, ClientID: "client-test-1", AccessTokenHash: hash,
				IssuedTokenVersion: version,
				ExpiresAt:          pgtype.Timestamptz{Time: expires, Valid: true},
			}); err != nil {
				t.Fatalf("CreateOAuthGrant(%s): %v", hash, err)
			}
		}

		row, err := q.ResolveOAuthGrantIdentity(ctx, "token-hash-carol")
		if err != nil {
			t.Fatalf("ResolveOAuthGrantIdentity: %v", err)
		}
		if row.UserID != carol || !row.ProUntil.Time.Equal(proUntil) || row.UltraUntil.Valid || row.ApiUntilStripe.Valid {
			t.Errorf("row = %+v, want carol with pro until %v and nothing else", row, proUntil)
		}
		var lastUsed pgtype.Timestamptz
		if err := pool.QueryRow(ctx, `SELECT last_used_at FROM oauth_grants WHERE access_token_hash = 'token-hash-carol'`).Scan(&lastUsed); err != nil {
			t.Fatal(err)
		}
		if lastUsed.Valid {
			t.Errorf("last_used_at = %v, want untouched: the rate limiter reads this on the hottest routes", lastUsed.Time)
		}

		if _, err := q.ResolveOAuthGrantIdentity(ctx, "token-hash-carol-expired"); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("expired grant err = %v, want pgx.ErrNoRows", err)
		}
		if _, err := q.BumpUserTokenVersion(ctx, carol); err != nil {
			t.Fatalf("BumpUserTokenVersion: %v", err)
		}
		if _, err := q.ResolveOAuthGrantIdentity(ctx, "token-hash-carol"); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("after bump, err = %v, want pgx.ErrNoRows", err)
		}
	})

	t.Run("ListOAuthGrantsByUser and DeleteOAuthGrant are owner-scoped", func(t *testing.T) {
		bob := testdb.VerifiedUser(t, pool, "oauth-bob@example.test")
		version, err := q.GetUserTokenVersion(ctx, bob)
		if err != nil {
			t.Fatalf("GetUserTokenVersion(bob): %v", err)
		}
		grant, err := q.CreateOAuthGrant(ctx, CreateOAuthGrantParams{
			UserID: bob, ClientID: "client-test-1", AccessTokenHash: "token-hash-bob",
			IssuedTokenVersion: version,
			ExpiresAt:          pgtype.Timestamptz{Time: time.Now().Add(30 * 24 * time.Hour), Valid: true},
		})
		if err != nil {
			t.Fatalf("CreateOAuthGrant(bob): %v", err)
		}

		rows, err := q.ListOAuthGrantsByUser(ctx, bob)
		if err != nil {
			t.Fatalf("ListOAuthGrantsByUser: %v", err)
		}
		if len(rows) != 1 || rows[0].ClientName != "Test MCP Client" {
			t.Errorf("rows = %+v", rows)
		}

		n, err := q.DeleteOAuthGrant(ctx, DeleteOAuthGrantParams{ID: grant.ID, UserID: alice})
		if err != nil {
			t.Fatalf("DeleteOAuthGrant(alice): %v", err)
		}
		if n != 0 {
			t.Errorf("alice deleted %d of bob's grants, want 0", n)
		}

		n, err = q.DeleteOAuthGrant(ctx, DeleteOAuthGrantParams{ID: grant.ID, UserID: bob})
		if err != nil {
			t.Fatalf("DeleteOAuthGrant(bob): %v", err)
		}
		if n != 1 {
			t.Errorf("bob deleted %d, want 1", n)
		}
	})
}
