//go:build integration

// Integration tests for passwordless sign-in by a mailed code, against a real Postgres.
// Run with: go test -tags=integration ./internal/api/handler/
package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/identity/accounts"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/auth/recentauth"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

type signInRig struct {
	app     *fiber.App
	mailer  *captureMailer
	pool    *pgxpool.Pool
	queries *db.Queries
}

// newSignInRig wires the real accounts service and code stores onto the sign-in routes,
// plus register and /auth/me for the takeover and session checks.
func newSignInRig(t *testing.T) *signInRig {
	t.Helper()
	pool := startPostgres(t)
	queries := db.New(pool)
	mailer := &captureMailer{}

	svc := accounts.New(accounts.NewQueriesRepository(queries, pool), authHasher{})
	svc.WithCodes(accounts.NewQueriesCodeStore(queries, pool), mailer)
	svc.WithSignInCodes(accounts.NewQueriesSignInCodeStore(queries, pool))

	iss := auth.NewIssuer("test-secret", time.Hour)
	h := &authHandlers{queries: queries, issuer: iss, accounts: svc, recentAuth: recentauth.NewStore(pool, time.Minute)}

	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	app.Post("/api/v1/auth/register", h.Register)
	app.Post("/api/v1/auth/code/request", newContract(contractHandlers{authHandlers: h}))
	app.Post("/api/v1/auth/code/verify", h.SignInWithCode)
	app.Get("/api/v1/auth/me", auth.RequireAuth(iss, queries), newContract(contractHandlers{authHandlers: h}))
	app.Post("/api/v2/auth/reauth/code/request", auth.RequireAuth(iss, queries), h.RequestReauthCode)
	app.Post("/api/v2/auth/reauth/code", auth.RequireAuth(iss, queries), h.ReauthWithCode)
	return &signInRig{app: app, mailer: mailer, pool: pool, queries: queries}
}

// reply is a response with its body read and closed.
type reply struct {
	status  int
	body    string
	cookies []*http.Cookie
}

func (r *signInRig) post(t *testing.T, path, body string) reply {
	t.Helper()
	resp := postAuthJSON(t, r.app, path, body, "")
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s: read body: %v", path, err)
	}
	return reply{status: resp.StatusCode, body: string(raw), cookies: resp.Cookies()}
}

func (r reply) session() string {
	for _, c := range r.cookies {
		if c.Name == auth.CookieName && c.Value != "" {
			return c.Value
		}
	}
	return ""
}

// me answers the status of GET /auth/me with the session cookie.
func (r *signInRig) me(t *testing.T, cookie string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), fiber.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Cookie", auth.CookieName+"="+cookie)
	resp, err := r.app.Test(req, 10_000)
	if err != nil {
		t.Fatalf("/auth/me: %v", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// requestCode asks for a code and returns the one mailed.
func (r *signInRig) requestCode(t *testing.T, email string) string {
	t.Helper()
	got := r.post(t, "/api/v1/auth/code/request", `{"email":"`+email+`"}`)
	if got.status != fiber.StatusAccepted {
		t.Fatalf("request code: status = %d (%s), want 202", got.status, got.body)
	}
	return r.mailer.signIn[len(r.mailer.signIn)-1]
}

func (r *signInRig) verify(t *testing.T, email, code string) reply {
	t.Helper()
	return r.post(t, "/api/v1/auth/code/verify", `{"email":"`+email+`","code":"`+code+`"}`)
}

type signedInUser struct {
	Data struct {
		ID            int64  `json:"id"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		HasPassword   bool   `json:"has_password"`
	} `json:"data"`
}

func decodeUser(t *testing.T, body string) signedInUser {
	t.Helper()
	var u signedInUser
	if err := json.Unmarshal([]byte(body), &u); err != nil {
		t.Fatalf("decode user: %v (%s)", err, body)
	}
	return u
}

func wrongCode(code string) string {
	if code == "000000" {
		return "111111"
	}
	return "000000"
}

func TestSignInCodeIssuesACodeToTheAddress(t *testing.T) {
	r := newSignInRig(t)
	code := r.requestCode(t, "Fresh@Example.test")
	if len(code) != 6 {
		t.Fatalf("code %q is not six digits", code)
	}
	if got := r.mailer.signInTo[0]; got != "fresh@example.test" {
		t.Fatalf("mailed to %q, want the lowercased address", got)
	}
	// A resend inside the cooldown is refused rather than mailing a second code.
	if got := r.post(t, "/api/v1/auth/code/request", `{"email":"fresh@example.test"}`); got.status != fiber.StatusTooManyRequests {
		t.Fatalf("resend: status = %d, want 429", got.status)
	}
	if len(r.mailer.signIn) != 1 {
		t.Fatalf("mailed %d codes, want 1", len(r.mailer.signIn))
	}
}

func TestSignInCodeCreatesAVerifiedPasswordlessAccount(t *testing.T) {
	r := newSignInRig(t)
	code := r.requestCode(t, "newcomer@example.test")

	got := r.verify(t, "newcomer@example.test", code)
	if got.status != fiber.StatusCreated {
		t.Fatalf("verify: status = %d (%s), want 201", got.status, got.body)
	}
	if got.session() == "" {
		t.Fatal("verify started no session")
	}
	u := decodeUser(t, got.body)
	if u.Data.Email != "newcomer@example.test" || !u.Data.EmailVerified || u.Data.HasPassword {
		t.Fatalf("user = %+v, want a verified, passwordless account at the address", u.Data)
	}
	// The code is single-use.
	if again := r.verify(t, "newcomer@example.test", code); again.status != fiber.StatusBadRequest {
		t.Fatalf("reuse: status = %d, want 400", again.status)
	}
}

func TestSignInCodeSignsIntoTheExistingAccount(t *testing.T) {
	r := newSignInRig(t)
	ctx := context.Background()
	existing, err := r.queries.CreateUser(ctx, db.CreateUserParams{
		Email: "member@example.test", PasswordHash: pgconv.TextValid("hash"), EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	got := r.verify(t, "MEMBER@example.test", r.requestCode(t, "member@example.test"))
	if got.status != fiber.StatusOK {
		t.Fatalf("verify: status = %d (%s), want 200", got.status, got.body)
	}
	u := decodeUser(t, got.body)
	if u.Data.ID != existing.ID || !u.Data.HasPassword {
		t.Fatalf("user = %+v, want account %d with its password kept", u.Data, existing.ID)
	}
	me := r.me(t, got.session())
	if me != fiber.StatusOK {
		t.Fatalf("/auth/me with the new session = %d, want 200", me)
	}
}

func TestSignInCodeSeizesASquattersUnverifiedAccount(t *testing.T) {
	r := newSignInRig(t)
	reg := r.post(t, "/api/v1/auth/register", `{"email":"victim@example.test","password":"password123"}`)
	if reg.status != fiber.StatusCreated {
		t.Fatalf("register: %d", reg.status)
	}
	squatter := reg.session()

	got := r.verify(t, "victim@example.test", r.requestCode(t, "victim@example.test"))
	if got.status != fiber.StatusOK {
		t.Fatalf("verify: status = %d (%s), want 200", got.status, got.body)
	}
	u := decodeUser(t, got.body)
	if u.Data.HasPassword || !u.Data.EmailVerified {
		t.Fatalf("user = %+v, want the squatter's password destroyed and the address verified", u.Data)
	}
	if status := r.me(t, squatter); status != fiber.StatusUnauthorized {
		t.Fatalf("the squatter's session answered %d, want 401", status)
	}
}

func TestSignInCodeRefusesAWrongCode(t *testing.T) {
	r := newSignInRig(t)
	code := r.requestCode(t, "guess@example.test")

	got := r.verify(t, "guess@example.test", wrongCode(code))
	if got.status != fiber.StatusBadRequest || got.session() != "" {
		t.Fatalf("wrong code: status = %d session=%q, want 400 and no session", got.status, got.session())
	}
	var users int
	if err := r.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM users WHERE email = 'guess@example.test'`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if users != 0 {
		t.Fatal("a wrong code created an account")
	}
	// The right code still works after one wrong guess.
	if ok := r.verify(t, "guess@example.test", code); ok.status != fiber.StatusCreated {
		t.Fatalf("right code after a wrong guess: status = %d, want 201", ok.status)
	}
}

func TestSignInCodeRefusesAnExpiredCode(t *testing.T) {
	r := newSignInRig(t)
	code := r.requestCode(t, "late@example.test")
	if _, err := r.pool.Exec(context.Background(),
		`UPDATE email_sign_in_codes SET expires_at = now() - interval '1 second' WHERE email = 'late@example.test'`); err != nil {
		t.Fatal(err)
	}

	got := r.verify(t, "late@example.test", code)
	if got.status != fiber.StatusBadRequest || got.session() != "" {
		t.Fatalf("expired code: status = %d session=%q, want 400 and no session", got.status, got.session())
	}
	if !strings.Contains(got.body, "expired") {
		t.Fatalf("expired code body = %s, want it to say the code expired", got.body)
	}
}

// TestSignInCodeDoesNotRevealAccounts pins the anti-enumeration contract: for a registered
// and an unregistered address the request answers byte-for-byte the same and mails a code
// either way, and a wrong code is refused byte-for-byte the same.
func TestSignInCodeDoesNotRevealAccounts(t *testing.T) {
	r := newSignInRig(t)
	if _, err := r.queries.CreateUser(context.Background(), db.CreateUserParams{
		Email: "known@example.test", PasswordHash: pgconv.TextValid("hash"), EmailVerified: true,
	}); err != nil {
		t.Fatal(err)
	}

	known := r.post(t, "/api/v1/auth/code/request", `{"email":"known@example.test"}`)
	unknown := r.post(t, "/api/v1/auth/code/request", `{"email":"unknown@example.test"}`)
	if known.status != unknown.status || known.body != unknown.body {
		t.Fatalf("request differs: known %d %q, unknown %d %q", known.status, known.body, unknown.status, unknown.body)
	}
	if len(r.mailer.signIn) != 2 {
		t.Fatalf("mailed %d codes, want one to each address", len(r.mailer.signIn))
	}

	knownWrong := r.verify(t, "known@example.test", wrongCode(r.mailer.signIn[0]))
	unknownWrong := r.verify(t, "unknown@example.test", wrongCode(r.mailer.signIn[1]))
	if knownWrong.status != unknownWrong.status || knownWrong.body != unknownWrong.body {
		t.Fatalf("wrong code differs: known %d %q, unknown %d %q",
			knownWrong.status, knownWrong.body, unknownWrong.status, unknownWrong.body)
	}
	neverAsked := r.verify(t, "never@example.test", "123456")
	if neverAsked.status != knownWrong.status || neverAsked.body != knownWrong.body {
		t.Fatalf("no outstanding code differs from a wrong one: %d %q", neverAsked.status, neverAsked.body)
	}
}

// withSession posts with the session cookie.
func (r *signInRig) withSession(t *testing.T, path, body, cookie string) reply {
	t.Helper()
	resp := postAuthJSON(t, r.app, path, body, cookie)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s: read body: %v", path, err)
	}
	return reply{status: resp.StatusCode, body: string(raw), cookies: resp.Cookies()}
}

// TestSignInCodeAccountCanConfirmItIsThem: an account a code created has no password and no
// provider, so a mailed code is its only way to earn the recent-auth proof gated actions need.
func TestSignInCodeAccountCanConfirmItIsThem(t *testing.T) {
	r := newSignInRig(t)
	signedIn := r.verify(t, "codeonly@example.test", r.requestCode(t, "codeonly@example.test"))
	if signedIn.status != fiber.StatusCreated {
		t.Fatalf("sign up: %d (%s)", signedIn.status, signedIn.body)
	}
	session := signedIn.session()
	// Past the resend cooldown the sign-in code left behind.
	if _, err := r.pool.Exec(context.Background(),
		`UPDATE email_sign_in_codes SET created_at = now() - interval '2 minutes' WHERE email = 'codeonly@example.test'`); err != nil {
		t.Fatal(err)
	}

	if got := r.withSession(t, "/api/v2/auth/reauth/code/request", "", session); got.status != fiber.StatusAccepted {
		t.Fatalf("reauth request: %d (%s), want 202", got.status, got.body)
	}
	if to := r.mailer.signInTo[len(r.mailer.signInTo)-1]; to != "codeonly@example.test" {
		t.Fatalf("reauth code mailed to %q, want the account's own address", to)
	}
	code := r.mailer.signIn[len(r.mailer.signIn)-1]
	if got := r.withSession(t, "/api/v2/auth/reauth/code", `{"code":"`+wrongCode(code)+`"}`, session); got.status != fiber.StatusBadRequest {
		t.Fatalf("wrong reauth code: %d, want 400", got.status)
	}
	got := r.withSession(t, "/api/v2/auth/reauth/code", `{"code":"`+code+`"}`, session)
	if got.status != fiber.StatusOK || !strings.Contains(got.body, "recent_auth_expires_at") {
		t.Fatalf("reauth: %d (%s), want 200 with the proof's expiry", got.status, got.body)
	}
	proof := false
	for _, c := range got.cookies {
		proof = proof || (c.Name == recentauth.CookieName && c.Value != "")
	}
	if !proof {
		t.Fatal("reauth set no recent-auth cookie")
	}
	// Without a session there is nobody to confirm.
	if anon := r.post(t, "/api/v2/auth/reauth/code/request", ""); anon.status != fiber.StatusUnauthorized {
		t.Fatalf("anonymous reauth request: %d, want 401", anon.status)
	}
}
