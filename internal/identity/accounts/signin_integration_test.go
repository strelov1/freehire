//go:build integration

// Passwordless sign-in against a real Postgres: the address-keyed code store (advisory lock,
// burn-not-delete, send window) and ClaimAddress's create / sign-in / seize / suspend paths.
// Run with: go test -tags=integration ./internal/identity/accounts/
package accounts_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/identity/accounts"
	"github.com/strelov1/freehire/internal/platform/db"
)

// signInMailer keeps the last sign-in code mailed to each address.
type signInMailer struct {
	mu    sync.Mutex
	codes map[string]string
	sent  int
}

func (m *signInMailer) SendVerificationCode(context.Context, string, string) error  { return nil }
func (m *signInMailer) SendPasswordResetCode(context.Context, string, string) error { return nil }
func (m *signInMailer) SendEmailChangeCode(context.Context, string, string) error   { return nil }
func (m *signInMailer) SendEmailChangedNotice(context.Context, string) error        { return nil }
func (m *signInMailer) SendSignInCode(_ context.Context, email, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.codes[email] = code
	m.sent++
	return nil
}

func signInSvc(pool *pgxpool.Pool) (*accounts.Service, *signInMailer) {
	q := db.New(pool)
	svc := accounts.New(oauthRepo(pool), plainHasher{})
	mailer := &signInMailer{codes: map[string]string{}}
	svc.WithCodes(accounts.NewQueriesCodeStore(q, pool), mailer)
	svc.WithSignInCodes(accounts.NewQueriesSignInCodeStore(q, pool))
	return svc, mailer
}

func TestSignInCode_CreatesThenSignsIntoTheAccount(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	svc, mailer := signInSvc(pool)
	const email = "code-new@example.test"

	if err := svc.RequestSignInCode(ctx, email); err != nil {
		t.Fatalf("RequestSignInCode: %v", err)
	}
	if err := svc.RequestSignInCode(ctx, email); !errors.Is(err, accounts.ErrResendTooSoon) {
		t.Fatalf("second request inside the cooldown = %v, want ErrResendTooSoon", err)
	}
	if _, _, err := svc.SignInWithCode(ctx, email, "000000", nil); !errors.Is(err, accounts.ErrInvalidCode) {
		t.Fatalf("wrong code = %v, want ErrInvalidCode", err)
	}
	tz := "Europe/Berlin"
	user, created, err := svc.SignInWithCode(ctx, email, mailer.codes[email], &tz)
	if err != nil || !created {
		t.Fatalf("SignInWithCode = created %v, %v; want a new account", created, err)
	}
	if !user.EmailVerified || user.Timezone == nil || *user.Timezone != tz {
		t.Errorf("new account = %+v, want verified with timezone %s", user, tz)
	}
	if got := readAccount(t, pool, email); got.hasPassword {
		t.Error("a code-created account must be passwordless")
	}
	if _, _, err := svc.SignInWithCode(ctx, email, mailer.codes[email], nil); !errors.Is(err, accounts.ErrInvalidCode) {
		t.Fatalf("reusing the spent code = %v, want ErrInvalidCode", err)
	}
	// The spent code is burnt, not deleted: its row still holds the cooldown.
	if err := svc.RequestSignInCode(ctx, email); !errors.Is(err, accounts.ErrResendTooSoon) {
		t.Fatalf("request right after signing in = %v, want ErrResendTooSoon", err)
	}
}

func TestSignInCode_SeizesAnUnverifiedPasswordAccount(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	svc, mailer := signInSvc(pool)
	const email = "code-squatted@example.test"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (email, password_hash, email_verified) VALUES ($1, 'squatter-hash', false)`, email); err != nil {
		t.Fatalf("seed squatter: %v", err)
	}
	before := readAccount(t, pool, email)

	if err := svc.RequestSignInCode(ctx, email); err != nil {
		t.Fatalf("RequestSignInCode: %v", err)
	}
	user, created, err := svc.SignInWithCode(ctx, email, mailer.codes[email], nil)
	if err != nil || created || user.ID != before.id {
		t.Fatalf("SignInWithCode = %d created %v, %v; want the existing account %d", user.ID, created, err, before.id)
	}
	after := readAccount(t, pool, email)
	if after.hasPassword || !after.verified || after.tokenVersion <= before.tokenVersion {
		t.Errorf("after = %+v, want the squatter's password gone, verified, sessions revoked", after)
	}
}

func TestSignInCode_RefusesASuspendedAccountAndConfirmsAnOwnAddress(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	svc, mailer := signInSvc(pool)
	const banned, owner = "code-banned@example.test", "code-owner@example.test"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (email, email_verified, banned_at, ban_reason)
		 VALUES ($1, true, now(), 'spam'), ($2, true, NULL, NULL)`,
		banned, owner); err != nil {
		t.Fatalf("seed accounts: %v", err)
	}

	if err := svc.RequestSignInCode(ctx, banned); err != nil {
		t.Fatalf("RequestSignInCode(banned): %v", err)
	}
	if _, _, err := svc.SignInWithCode(ctx, banned, mailer.codes[banned], nil); !errors.Is(err, accounts.ErrAccountSuspended) {
		t.Fatalf("banned sign-in = %v, want ErrAccountSuspended", err)
	}

	if err := svc.RequestSignInCode(ctx, owner); err != nil {
		t.Fatalf("RequestSignInCode(owner): %v", err)
	}
	if err := svc.ConfirmSignInCode(ctx, owner, mailer.codes[owner]); err != nil {
		t.Fatalf("ConfirmSignInCode: %v", err)
	}
	if err := svc.ConfirmSignInCode(ctx, owner, mailer.codes[owner]); !errors.Is(err, accounts.ErrInvalidCode) {
		t.Fatalf("confirming twice = %v, want ErrInvalidCode", err)
	}
}

// Two first requests for one address race with no row to lock: the advisory lock must let
// exactly one through the cooldown.
func TestSignInCode_ConcurrentFirstRequestsMailOneCode(t *testing.T) {
	pool := startPostgres(t)
	svc, mailer := signInSvc(pool)
	const email = "code-race@example.test"

	const n = 4
	errs := make([]error, n)
	var start, done sync.WaitGroup
	start.Add(1)
	for i := range n {
		done.Add(1)
		go func() {
			defer done.Done()
			start.Wait()
			errs[i] = svc.RequestSignInCode(context.Background(), email)
		}()
	}
	start.Done()
	done.Wait()

	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, accounts.ErrResendTooSoon):
			t.Fatalf("RequestSignInCode = %v, want nil or ErrResendTooSoon", err)
		}
	}
	if ok != 1 || mailer.sent != 1 {
		t.Fatalf("%d requests passed and %d codes were mailed, want exactly one", ok, mailer.sent)
	}
}

// A password reset holding the squatted row when the code sign-in starts: the claim must
// wait for it and then see a verified account, not seize it on a stale read.
func TestSignInCode_WaitsForAResetBeforeDecidingToSeize(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	svc, mailer := signInSvc(pool)
	const email = "code-reset-race@example.test"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (email, password_hash, email_verified) VALUES ($1, 'old-hash', false)`, email); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	if err := svc.RequestSignInCode(ctx, email); err != nil {
		t.Fatalf("RequestSignInCode: %v", err)
	}

	reset, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin reset: %v", err)
	}
	defer func() { _ = reset.Rollback(ctx) }()
	if _, err := reset.Exec(ctx,
		`UPDATE users SET password_hash = 'reset-hash', email_verified = true WHERE lower(email) = $1`, email); err != nil {
		t.Fatalf("reset: %v", err)
	}

	signedIn := make(chan error, 1)
	go func() {
		_, _, err := svc.SignInWithCode(ctx, email, mailer.codes[email], nil)
		signedIn <- err
	}()
	// The sign-in must be blocked on the reset's row lock, not done already.
	var waiting bool
	for range 50 {
		if err := pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FOR UPDATE%')`,
		).Scan(&waiting); err != nil {
			t.Fatalf("read lock waits: %v", err)
		}
		if waiting {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("the code sign-in did not wait for the reset's row lock")
	}
	if err := reset.Commit(ctx); err != nil {
		t.Fatalf("commit reset: %v", err)
	}
	if err := <-signedIn; err != nil {
		t.Fatalf("SignInWithCode: %v", err)
	}
	if got := readAccount(t, pool, email); !got.hasPassword {
		t.Error("the password the reset just set was destroyed by a stale seize")
	}
}
