package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/candidate/atscheck"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/userprofile"
)

// scopedKeys resolves two fixed bearer tokens: a full-scope key and a narrow cv key, both user 1's.
type scopedKeys struct{}

const (
	fullKeyToken = "fhk_full"
	cvKeyToken   = "fhk_cv"
)

func (scopedKeys) AuthenticateAPIKey(_ context.Context, hash string) (auth.APIKeyIdentity, error) {
	switch hash {
	case auth.HashAPIKey(fullKeyToken):
		return auth.APIKeyIdentity{UserID: 1, Scope: auth.ScopeFull, KeyID: 10}, nil
	case auth.HashAPIKey(cvKeyToken):
		return auth.APIKeyIdentity{UserID: 1, Scope: auth.ScopeCV, KeyID: 11}, nil
	}
	return auth.APIKeyIdentity{}, pgx.ErrNoRows
}

// atsRoutesApp mounts the ATS report through resumeHandlers.register behind the real
// cookie-or-key gate and the real paid-AI gate over plans.
func atsRoutesApp(t *testing.T, plans paidEntitlement) (*fiber.App, string) {
	t.Helper()
	iss := auth.NewIssuer("test-secret", time.Hour)
	cookie, err := iss.Issue(1, testTokenVersion)
	if err != nil {
		t.Fatalf("issue cookie: %v", err)
	}
	h := &resumeHandlers{
		userProfile: userprofile.New(ownedProfile()),
		facets:      atsFacets(),
		resume:      storeWithCV(t, "Backend engineer. Golang, Kafka."),
		atsAnalyzer: atscheck.NewAnalyzer(nil),
		atsCache:    newFakeATSCache(),
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	keyAuth := auth.RequireAuthOrKey(iss, testVersions, scopedKeys{})
	h.register(app.Group("/api/v1"), middleware{key: keyAuth, cookie: auth.RequireAuth(iss, testVersions), paidAI: paidAIGate(plans)},
		newContract(contractHandlers{resumeHandlers: h}))
	return app, cookie
}

func atsRequest(t *testing.T, app *fiber.App, method, cookie, bearer string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v1/me/profile/ats-report", nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	if bearer != "" {
		req.Header.Set(fiber.HeaderAuthorization, "Bearer "+bearer)
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// The ATS report is the person's own CV feedback, so their agent reads it with a full-scope
// key as the browser does with the cookie. A narrow cv key is refused, and the model review
// stays behind the paid gate whatever the credential.
func TestATSReportAdmitsAFullScopeKey(t *testing.T) {
	free, _ := atsRoutesApp(t, &fakeEntitlement{tier: plan.TierFree})
	pro, cookie := atsRoutesApp(t, &fakeEntitlement{tier: plan.TierPro})
	for _, tc := range []struct {
		name           string
		app            *fiber.App
		method         string
		cookie, bearer string
		want           int
	}{
		{"GET with the cookie", free, fiber.MethodGet, cookie, "", fiber.StatusOK},
		{"GET with a full key", free, fiber.MethodGet, "", fullKeyToken, fiber.StatusOK},
		{"GET with a cv key", free, fiber.MethodGet, "", cvKeyToken, fiber.StatusForbidden},
		{"GET with nothing", free, fiber.MethodGet, "", "", fiber.StatusUnauthorized},
		{"POST with a full key on free", free, fiber.MethodPost, "", fullKeyToken, fiber.StatusPaymentRequired},
		{"POST with a full key on pro", pro, fiber.MethodPost, "", fullKeyToken, fiber.StatusOK},
		{"POST with the cookie on pro", pro, fiber.MethodPost, cookie, "", fiber.StatusOK},
		{"POST with a cv key on pro", pro, fiber.MethodPost, "", cvKeyToken, fiber.StatusForbidden},
	} {
		if got := atsRequest(t, tc.app, tc.method, tc.cookie, tc.bearer); got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, got, tc.want)
		}
	}
}
