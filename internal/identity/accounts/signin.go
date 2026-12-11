package accounts

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/observability"
)

// Passwordless sign-in: a code mailed to an address signs into the account holding it, or
// creates one. Codes are keyed by the address, not an account, so issuing one never looks
// an account up: the request side cannot tell whether the address is registered.

const (
	// signInSendWindow and maxSignInSendsPerWindow cap how many codes one address is sent.
	// With maxCodeAttempts per code they bound guessing per address to
	// maxCodeAttempts*maxSignInSendsPerWindow per window, whatever the caller's IP.
	signInSendWindow        = time.Hour
	maxSignInSendsPerWindow = 5
)

// ErrTooManyCodes reports an address that hit its hourly send cap.
var ErrTooManyCodes = errors.New("accounts: too many codes sent to this address")

// SignInCode is an address's outstanding sign-in code and its send window.
type SignInCode struct {
	Hash            string
	ExpiresAt       time.Time
	Attempts        int32
	IssuedAt        time.Time
	WindowStartedAt time.Time
	WindowSends     int32
}

// SignInCodeStore keeps at most one outstanding sign-in code per lowercased address.
// Begin must return a real transaction, for the same reason as CodeStore.
type SignInCodeStore interface {
	// LockAddress holds a transaction-scoped lock on the address, so two first requests for
	// it (no row to lock yet) cannot both pass the cooldown.
	LockAddress(ctx context.Context, email string) error
	SignInCodeForUpdate(ctx context.Context, email string) (SignInCode, error)
	UpsertSignInCode(ctx context.Context, email, codeHash string, expiresAt, windowStartedAt time.Time, windowSends int32) error
	BumpSignInCodeAttempts(ctx context.Context, email string) error
	// SpendSignInCode burns the code but keeps the row: it carries the send limits.
	SpendSignInCode(ctx context.Context, email string) error
	PurgeStaleSignInCodes(ctx context.Context, before time.Time) error
	WithTx(tx pgx.Tx) SignInCodeStore
	Begin(ctx context.Context) (pgx.Tx, error)
}

// WithSignInCodes enables passwordless sign-in. It also needs WithCodes' mailer.
func (s *Service) WithSignInCodes(store SignInCodeStore) { s.signInCodes = store }

func (s *Service) signInEnabled() bool { return s.signInCodes != nil && s.mailer != nil }

// RequestSignInCode mails a sign-in code to the address. The work and the mail are the
// same whether or not an account holds the address. Errors: ErrInvalidEmail,
// ErrResendTooSoon (60 s cooldown), ErrTooManyCodes (hourly cap), ErrMailUnavailable.
func (s *Service) RequestSignInCode(ctx context.Context, email string) error {
	if !s.signInEnabled() {
		return ErrMailUnavailable
	}
	addr, err := normalizeEmail(email)
	if err != nil {
		return ErrInvalidEmail
	}
	code, err := s.issueSignInCode(ctx, addr)
	if err != nil {
		return err
	}
	return s.mailer.SendSignInCode(ctx, addr, code)
}

// issueSignInCode mints and stores a fresh code under the cooldown and the hourly cap,
// in one transaction. A send failure after it leaves the code stored, so a retry inside
// the cooldown is refused rather than minting a second code.
func (s *Service) issueSignInCode(ctx context.Context, addr string) (string, error) {
	tx, err := s.signInCodes.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	store := s.signInCodes.WithTx(tx)
	if err := store.LockAddress(ctx, addr); err != nil {
		return "", err
	}

	now := s.now()
	windowStart, sends := now, int32(1)
	existing, err := store.SignInCodeForUpdate(ctx, addr)
	switch {
	case err == nil:
		if now.Sub(existing.IssuedAt) < resendCooldown {
			return "", ErrResendTooSoon
		}
		if now.Sub(existing.WindowStartedAt) < signInSendWindow {
			if existing.WindowSends >= maxSignInSendsPerWindow {
				return "", ErrTooManyCodes
			}
			windowStart, sends = existing.WindowStartedAt, existing.WindowSends+1
		}
	case !errors.Is(err, ErrNoCode):
		return "", err
	}

	code, err := newCode()
	if err != nil {
		return "", err
	}
	hash, err := s.hasher.Hash(code)
	if err != nil {
		return "", err
	}
	if err := store.UpsertSignInCode(ctx, addr, hash, now.Add(codeTTL), windowStart, sends); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	// Housekeeping, after the commit so it can neither fail the code nor hold its lock while
	// deleting other addresses' rows. A row whose code expired before the window could have
	// started is past both limits.
	if err := s.signInCodes.PurgeStaleSignInCodes(ctx, now.Add(-signInSendWindow)); err != nil {
		log.Printf("accounts: purge stale sign-in codes: %v", err)
	}
	return code, nil
}

// SignInWithCode spends the address's code and returns the account it signs into,
// creating a passwordless, verified one when none holds the address (created reports
// which). A wrong, spent or burnt code is ErrInvalidCode whether or not an account
// exists; ErrCodeExpired asks for a new one; a banned account is ErrAccountSuspended,
// shown only to whoever proved the code.
func (s *Service) SignInWithCode(ctx context.Context, email, code string, timezone *string) (User, bool, error) {
	if !s.signInEnabled() {
		return User{}, false, ErrMailUnavailable
	}
	addr, err := normalizeEmail(email)
	if err != nil {
		return User{}, false, ErrInvalidCode // no code was ever mailed there
	}
	if timezone != nil && !validTimezone(*timezone) {
		timezone = nil
	}
	user, created, err := s.signInWithCode(ctx, addr, code, timezone)
	if errors.Is(err, ErrEmailRace) {
		// A concurrent sign-up created the account first and our transaction rolled back
		// with the code unspent: the retry signs into that account.
		user, created, err = s.signInWithCode(ctx, addr, code, timezone)
	}
	if err != nil {
		return User{}, false, err
	}
	if created {
		observability.RecordRegistration()
	}
	return user, created, nil
}

func (s *Service) signInWithCode(ctx context.Context, addr, presented string, timezone *string) (User, bool, error) {
	tx, err := s.signInCodes.Begin(ctx)
	if err != nil {
		return User{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.consumeSignInCodeTx(ctx, tx, addr, presented); err != nil {
		return User{}, false, err
	}

	user, created, err := s.repo.WithTx(tx).ClaimAddress(ctx, addr, timezone)
	if err != nil {
		return User{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, false, err
	}
	return user, created, nil
}

// consumeSignInCodeTx checks the presented code inside tx with consumeCodeTx's rules: an
// absent, spent or burnt code is ErrInvalidCode, an expired one ErrCodeExpired. A wrong guess
// bumps attempts and commits tx itself, since rolling the bump back would make the attempt
// limit unreachable; the caller then only returns the error.
func (s *Service) consumeSignInCodeTx(ctx context.Context, tx pgx.Tx, addr, presented string) error {
	err := s.checkSignInCodeTx(ctx, s.signInCodes.WithTx(tx), addr, presented)
	if errors.Is(err, ErrInvalidCode) {
		if cerr := tx.Commit(ctx); cerr != nil {
			return fmt.Errorf("commit the failed attempt: %w", cerr)
		}
	}
	return err
}

func (s *Service) checkSignInCodeTx(ctx context.Context, store SignInCodeStore, addr, presented string) error {
	if err := store.LockAddress(ctx, addr); err != nil {
		return err
	}
	stored, err := store.SignInCodeForUpdate(ctx, addr)
	if errors.Is(err, ErrNoCode) {
		return ErrInvalidCode
	}
	if err != nil {
		return err
	}
	if stored.Attempts >= maxCodeAttempts {
		return ErrInvalidCode
	}
	if s.now().After(stored.ExpiresAt) {
		return ErrCodeExpired
	}
	if s.hasher.Check(stored.Hash, presented) != nil {
		if err := store.BumpSignInCodeAttempts(ctx, addr); err != nil {
			return err
		}
		return ErrInvalidCode
	}
	return store.SpendSignInCode(ctx, addr)
}

// ConfirmSignInCode spends a sign-in code mailed to the address without signing in: it is
// how an account proves control of its own address again (recent authentication), which a
// passwordless account with no provider has no other way to do.
func (s *Service) ConfirmSignInCode(ctx context.Context, email, code string) error {
	if !s.signInEnabled() {
		return ErrMailUnavailable
	}
	addr, err := normalizeEmail(email)
	if err != nil {
		return ErrInvalidCode
	}
	tx, err := s.signInCodes.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.consumeSignInCodeTx(ctx, tx, addr, code); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
