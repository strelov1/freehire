package accounts

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// fakeSignInCodes is an in-memory SignInCodeStore whose transactions really roll back: a
// rollback restores the map as it was at Begin, which the creation-race retry relies on.
type fakeSignInCodes struct {
	codes    map[string]SignInCode
	snapshot map[string]SignInCode
	purged   []time.Time
}

type fakeSignInTx struct {
	pgx.Tx
	f    *fakeSignInCodes
	done bool
}

func (tx *fakeSignInTx) Commit(context.Context) error { tx.done = true; return nil }

func (tx *fakeSignInTx) Rollback(context.Context) error {
	if !tx.done {
		tx.done = true
		tx.f.codes = tx.f.snapshot
	}
	return nil
}

func newFakeSignInCodes() *fakeSignInCodes {
	return &fakeSignInCodes{codes: map[string]SignInCode{}}
}

func (f *fakeSignInCodes) WithTx(pgx.Tx) SignInCodeStore { return f }

func (f *fakeSignInCodes) Begin(context.Context) (pgx.Tx, error) {
	f.snapshot = maps.Clone(f.codes)
	return &fakeSignInTx{f: f}, nil
}

func (f *fakeSignInCodes) SignInCodeForUpdate(_ context.Context, email string) (SignInCode, error) {
	c, ok := f.codes[email]
	if !ok {
		return SignInCode{}, ErrNoCode
	}
	return c, nil
}

func (f *fakeSignInCodes) UpsertSignInCode(_ context.Context, email, hash string, expiresAt, windowStart time.Time, sends int32) error {
	f.codes[email] = SignInCode{Hash: hash, ExpiresAt: expiresAt, IssuedAt: expiresAt.Add(-codeTTL),
		WindowStartedAt: windowStart, WindowSends: sends}
	return nil
}

func (f *fakeSignInCodes) BumpSignInCodeAttempts(_ context.Context, email string) error {
	c := f.codes[email]
	c.Attempts++
	f.codes[email] = c
	return nil
}

func (f *fakeSignInCodes) LockAddress(context.Context, string) error { return nil }

func (f *fakeSignInCodes) SpendSignInCode(_ context.Context, email string) error {
	c := f.codes[email]
	c.Attempts = maxCodeAttempts
	f.codes[email] = c
	return nil
}

func (f *fakeSignInCodes) PurgeStaleSignInCodes(_ context.Context, before time.Time) error {
	f.purged = append(f.purged, before)
	return nil
}

// signInService wires a Service to the doubles with a movable clock.
func signInService(repo Repository) (*Service, *fakeSignInCodes, *fakeMailer, *time.Time) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	s := New(repo, &fakeHasher{})
	mailer := &fakeMailer{}
	s.WithCodes(newFakeCodes(), mailer)
	store := newFakeSignInCodes()
	s.WithSignInCodes(store)
	s.now = func() time.Time { return now }
	return s, store, mailer, &now
}

// mailedCode returns the code of the last sign-in mail.
func mailedCode(t *testing.T, m *fakeMailer) string {
	t.Helper()
	if len(m.signIn) == 0 {
		t.Fatal("no sign-in code was mailed")
	}
	last := m.signIn[len(m.signIn)-1]
	return last[strings.LastIndex(last, ":")+1:]
}

func TestRequestSignInCodeMailsTheNormalisedAddress(t *testing.T) {
	s, _, mailer, _ := signInService(&fakeRepo{})
	if err := s.RequestSignInCode(context.Background(), "  Someone@Example.TEST "); err != nil {
		t.Fatalf("RequestSignInCode: %v", err)
	}
	if len(mailer.signIn) != 1 || !strings.HasPrefix(mailer.signIn[0], "someone@example.test:") {
		t.Fatalf("mailed %v, want one code to the lowercased address", mailer.signIn)
	}
}

func TestRequestSignInCodeNeverLooksAnAccountUp(t *testing.T) {
	// Seeded, so any lookup advances the call index (an empty fakeRepo returns before it does).
	repo := &fakeRepo{userByEmailResults: []userByEmailResult{{err: ErrUserNotFound}}}
	s, _, _, _ := signInService(repo)
	if err := s.RequestSignInCode(context.Background(), "someone@example.test"); err != nil {
		t.Fatalf("RequestSignInCode: %v", err)
	}
	if repo.userByEmailCallIdx != 0 || len(repo.claimCalls) != 0 {
		t.Fatal("issuing a sign-in code read the accounts; the answer could then depend on them")
	}
}

func TestRequestSignInCodeRejectsAMalformedAddress(t *testing.T) {
	s, _, _, _ := signInService(&fakeRepo{})
	if err := s.RequestSignInCode(context.Background(), "not an address"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("err = %v, want ErrInvalidEmail", err)
	}
}

func TestRequestSignInCodeHonoursTheCooldownAndTheHourlyCap(t *testing.T) {
	s, _, _, now := signInService(&fakeRepo{})
	ctx := context.Background()
	const addr = "someone@example.test"

	if err := s.RequestSignInCode(ctx, addr); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := s.RequestSignInCode(ctx, addr); !errors.Is(err, ErrResendTooSoon) {
		t.Fatalf("resend inside the cooldown: err = %v, want ErrResendTooSoon", err)
	}
	for i := 2; i <= maxSignInSendsPerWindow; i++ {
		*now = now.Add(resendCooldown)
		if err := s.RequestSignInCode(ctx, addr); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	*now = now.Add(resendCooldown)
	if err := s.RequestSignInCode(ctx, addr); !errors.Is(err, ErrTooManyCodes) {
		t.Fatalf("send over the cap: err = %v, want ErrTooManyCodes", err)
	}
	*now = now.Add(signInSendWindow)
	if err := s.RequestSignInCode(ctx, addr); err != nil {
		t.Fatalf("send after the window: %v", err)
	}
}

func TestSignInWithCodeCreatesOrSignsIn(t *testing.T) {
	for _, created := range []bool{true, false} {
		repo := &fakeRepo{claimResults: []claimResult{{user: User{ID: 7, Email: "someone@example.test"}, created: created}}}
		s, store, mailer, _ := signInService(repo)
		ctx := context.Background()
		if err := s.RequestSignInCode(ctx, "someone@example.test"); err != nil {
			t.Fatal(err)
		}
		user, gotCreated, err := s.SignInWithCode(ctx, "SOMEONE@example.test", mailedCode(t, mailer), nil)
		if err != nil {
			t.Fatalf("SignInWithCode: %v", err)
		}
		if user.ID != 7 || gotCreated != created {
			t.Fatalf("got user %d created=%v, want 7 created=%v", user.ID, gotCreated, created)
		}
		if _, _, err := s.SignInWithCode(ctx, "someone@example.test", mailedCode(t, mailer), nil); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("reusing the code: err = %v, want ErrInvalidCode", err)
		}
		if _, ok := store.codes["someone@example.test"]; !ok {
			t.Fatal("spending the code dropped the row that carries the send limits")
		}
	}
}

func TestSignInKeepsTheSendLimits(t *testing.T) {
	repo := &fakeRepo{claimResults: []claimResult{{user: User{ID: 7}}}}
	s, _, mailer, _ := signInService(repo)
	ctx := context.Background()
	if err := s.RequestSignInCode(ctx, "someone@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SignInWithCode(ctx, "someone@example.test", mailedCode(t, mailer), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.RequestSignInCode(ctx, "someone@example.test"); !errors.Is(err, ErrResendTooSoon) {
		t.Fatalf("a request right after signing in: err = %v, want ErrResendTooSoon", err)
	}
}

func TestConfirmSignInCodeSpendsTheCodeWithoutTheAccounts(t *testing.T) {
	repo := &fakeRepo{}
	s, _, mailer, _ := signInService(repo)
	ctx := context.Background()
	if err := s.RequestSignInCode(ctx, "member@example.test"); err != nil {
		t.Fatal(err)
	}
	code := mailedCode(t, mailer)
	if err := s.ConfirmSignInCode(ctx, "member@example.test", wrongSignInCode(code)); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("wrong code: err = %v, want ErrInvalidCode", err)
	}
	if err := s.ConfirmSignInCode(ctx, "member@example.test", code); err != nil {
		t.Fatalf("right code: %v", err)
	}
	if err := s.ConfirmSignInCode(ctx, "member@example.test", code); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("reused code: err = %v, want ErrInvalidCode", err)
	}
	if len(repo.claimCalls) != 0 {
		t.Fatal("confirming a code resolved an account")
	}
}

func wrongSignInCode(code string) string {
	if code == "000000" {
		return "111111"
	}
	return "000000"
}

func TestSignInWithCodeRefusesAWrongCodeAndBurnsIt(t *testing.T) {
	repo := &fakeRepo{claimResults: []claimResult{{user: User{ID: 7}}}}
	s, _, mailer, _ := signInService(repo)
	ctx := context.Background()
	const addr = "someone@example.test"
	if err := s.RequestSignInCode(ctx, addr); err != nil {
		t.Fatal(err)
	}
	good := mailedCode(t, mailer)
	wrong := wrongSignInCode(good)
	for i := 0; i < maxCodeAttempts; i++ {
		if _, _, err := s.SignInWithCode(ctx, addr, wrong, nil); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("guess %d: err = %v, want ErrInvalidCode", i, err)
		}
	}
	if _, _, err := s.SignInWithCode(ctx, addr, good, nil); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("the right code after the attempt limit: err = %v, want ErrInvalidCode", err)
	}
	if len(repo.claimCalls) != 0 {
		t.Fatal("a refused code reached the accounts")
	}
}

func TestSignInWithCodeRefusesAnExpiredCode(t *testing.T) {
	s, _, mailer, now := signInService(&fakeRepo{})
	ctx := context.Background()
	if err := s.RequestSignInCode(ctx, "someone@example.test"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(codeTTL + time.Second)
	if _, _, err := s.SignInWithCode(ctx, "someone@example.test", mailedCode(t, mailer), nil); !errors.Is(err, ErrCodeExpired) {
		t.Fatalf("err = %v, want ErrCodeExpired", err)
	}
}

func TestSignInWithCodeIsTheSameRefusalWithoutACode(t *testing.T) {
	s, _, _, _ := signInService(&fakeRepo{})
	for _, addr := range []string{"nobody@example.test", "not an address"} {
		if _, _, err := s.SignInWithCode(context.Background(), addr, "123456", nil); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("%q: err = %v, want ErrInvalidCode", addr, err)
		}
	}
}

func TestSignInWithCodeRetriesALostCreationRace(t *testing.T) {
	repo := &fakeRepo{claimResults: []claimResult{{err: ErrEmailRace}, {user: User{ID: 9}}}}
	s, _, mailer, _ := signInService(repo)
	ctx := context.Background()
	if err := s.RequestSignInCode(ctx, "someone@example.test"); err != nil {
		t.Fatal(err)
	}
	user, created, err := s.SignInWithCode(ctx, "someone@example.test", mailedCode(t, mailer), nil)
	if err != nil || user.ID != 9 || created {
		t.Fatalf("got user %d created=%v err=%v, want the concurrently created account 9", user.ID, created, err)
	}
}

func TestSignInWithCodeReportsASuspendedAccount(t *testing.T) {
	repo := &fakeRepo{claimResults: []claimResult{{err: ErrAccountSuspended}}}
	s, _, mailer, _ := signInService(repo)
	ctx := context.Background()
	if err := s.RequestSignInCode(ctx, "banned@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SignInWithCode(ctx, "banned@example.test", mailedCode(t, mailer), nil); !errors.Is(err, ErrAccountSuspended) {
		t.Fatalf("err = %v, want ErrAccountSuspended", err)
	}
}
