package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/application/gmailsync"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/platform/tokencrypt"
)

// The Gmail callback is a top-level browser navigation returning from Google, not
// an XHR: a caller whose session cookie did not survive the round-trip must land
// back on Integrations with an error marker, never on a JSON 401 with no way forward.
// This is the shape the handler was written for — RequireAuth on the route made its
// own unauthenticated branch unreachable and rendered `{"error":"not authenticated"}`
// into the browser instead.
func TestGmailCallbackWithoutSessionRedirectsInsteadOfJSON(t *testing.T) {
	app, frontend := newGmailCallbackApp(t)

	// No auth cookie: the state the browser carried back is irrelevant, the session
	// is what is missing.
	resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), "GET", "/api/v1/me/gmail/callback?state=abc&code=xyz", nil), -1)
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusFound {
		t.Fatalf("status = %d, want %d (a redirect, not a JSON error)", resp.StatusCode, fiber.StatusFound)
	}
	if got, want := resp.Header.Get("Location"), frontend+"/my/integrations?gmail_error=auth"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

// A signed-in caller whose state cookie is missing or mismatched is the CSRF case:
// it must be refused, and refused the same way — a redirect carrying the marker, so
// the SPA can explain what happened.
func TestGmailCallbackStateMismatchRedirects(t *testing.T) {
	app, frontend := newGmailCallbackApp(t)

	iss := auth.NewIssuer(testGmailSecret, time.Hour)
	token, err := iss.Issue(1, testTokenVersion)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	r := httptest.NewRequestWithContext(context.Background(), "GET", "/api/v1/me/gmail/callback?state=abc&code=xyz", nil)
	r.Header.Set("Cookie", auth.CookieName+"="+token)
	resp, err := app.Test(r, -1)
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusFound)
	}
	if got, want := resp.Header.Get("Location"), frontend+"/my/integrations?gmail_error=state"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

// The same two guards (missing session, state mismatch) hold for both
// Google callbacks in this file, not just Gmail's — locked in here before any shared
// refactor of their common prefix.
func TestGoogleCallbacksGuardEveryFlow(t *testing.T) {
	for _, tc := range []struct {
		name        string
		path        string
		stateCookie string
		errorParam  string
	}{
		{"gmail", "/api/v1/me/gmail/callback", gmailStateCookieName, "gmail_error"},
		{"calendar", "/api/v1/me/calendar/callback", calendarStateCookieName, "calendar_error"},
	} {
		t.Run(tc.name+"/no session", func(t *testing.T) {
			app, frontend := newGmailCallbackApp(t)
			resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), "GET", tc.path+"?state=abc&code=xyz", nil), -1)
			if err != nil {
				t.Fatalf("callback: %v", err)
			}
			defer resp.Body.Close()
			if got, want := resp.Header.Get("Location"), frontend+"/my/integrations?"+tc.errorParam+"=auth"; got != want {
				t.Errorf("Location = %q, want %q", got, want)
			}
		})
		t.Run(tc.name+"/state mismatch", func(t *testing.T) {
			app, frontend := newGmailCallbackApp(t)
			iss := auth.NewIssuer(testGmailSecret, time.Hour)
			token, err := iss.Issue(1, testTokenVersion)
			if err != nil {
				t.Fatalf("issue: %v", err)
			}
			r := httptest.NewRequestWithContext(context.Background(), "GET", tc.path+"?state=abc&code=xyz", nil)
			r.Header.Set("Cookie", auth.CookieName+"="+token)
			resp, err := app.Test(r, -1)
			if err != nil {
				t.Fatalf("callback: %v", err)
			}
			defer resp.Body.Close()
			if got, want := resp.Header.Get("Location"), frontend+"/my/integrations?"+tc.errorParam+"=state"; got != want {
				t.Errorf("Location = %q, want %q", got, want)
			}
		})
	}
}

const testGmailSecret = "test-secret-that-is-long-enough-0001"

// newGmailCallbackApp mounts the real route table (register), so the middleware the
// callback is actually served behind is what these tests exercise.
func newGmailCallbackApp(t *testing.T) (*fiber.App, string) {
	t.Helper()
	return newGmailCallbackAppWithScheduling(t, schedulingAccess{})
}

func newGmailCallbackAppWithScheduling(t *testing.T, access schedulingAccess) (*fiber.App, string) {
	t.Helper()
	cipher, err := tokencrypt.New([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	const frontend = "https://freehire.me"
	h := newInboxHandlers(nil, nil, gmailsync.NewConnector("id", "secret", frontend), cipher, frontend, true, "")

	h.scheduling = access

	iss := auth.NewIssuer(testGmailSecret, time.Hour)
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	h.register(app.Group("/api/v1"), middleware{
		paidAI:         markPaidAI,
		cookie:         auth.RequireAuth(iss, testVersions),
		optionalCookie: auth.OptionalCookieAuth(iss, testVersions),
		key:            auth.RequireAuthOrKey(iss, testVersions, nil),
	}, newContract(contractHandlers{inboxHandlers: h}))
	return app, frontend
}

// A consent the candidate DECLINED comes back with ?error=access_denied and no code, and
// the provider echoes the state on that redirect too — so passing the state check says
// nothing about whether anything was granted. Treating a missing code as "nothing to do"
// sent them to ?gmail=connected, which told them their mailbox was connected at the exact
// moment they had refused it, and the Integrations page then showed a Mail card with no
// address behind it.
func TestGoogleCallbacksReportARefusalInsteadOfClaimingSuccess(t *testing.T) {
	for _, tc := range []struct {
		name  string
		path  string
		state string
		query string
		want  string
	}{
		{"mail declined", "/api/v1/me/gmail/callback", gmailStateCookieName, "error=access_denied", "gmail_error=denied"},
		{"mail returned nothing", "/api/v1/me/gmail/callback", gmailStateCookieName, "", "gmail_error=exchange"},
		{"calendar declined", "/api/v1/me/calendar/callback", calendarStateCookieName, "error=access_denied", "calendar_error=denied"},
		{"calendar returned nothing", "/api/v1/me/calendar/callback", calendarStateCookieName, "", "calendar_error=exchange"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, frontend := newGmailCallbackApp(t)
			iss := auth.NewIssuer(testGmailSecret, time.Hour)
			token, err := iss.Issue(1, testTokenVersion)
			if err != nil {
				t.Fatalf("issue: %v", err)
			}
			url := tc.path + "?state=abc"
			if tc.query != "" {
				url += "&" + tc.query
			}
			r := httptest.NewRequestWithContext(context.Background(), "GET", url, nil)
			r.Header.Set("Cookie", auth.CookieName+"="+token+"; "+tc.state+"=abc")

			resp, err := app.Test(r, -1)
			if err != nil {
				t.Fatalf("callback: %v", err)
			}
			defer resp.Body.Close()
			if got, want := resp.Header.Get("Location"), frontend+"/my/integrations?"+tc.want; got != want {
				t.Errorf("Location = %q, want %q", got, want)
			}
		})
	}
}

// Google's consent screen lets a person untick one of the calendar consent's scopes. The
// grant is kept, but the callback must not report success for features it cannot run.
func TestCheckCalendarGrant(t *testing.T) {
	for _, tc := range []struct {
		name    string
		scopes  []string
		partial bool
	}{
		{"both granted", []string{gmailsync.CalendarScope, gmailsync.CalendarEventsScope}, false},
		{"read declined", []string{gmailsync.CalendarEventsScope}, true},
		{"write declined", []string{gmailsync.CalendarScope}, true},
		{"response did not say", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := errors.Is(checkCalendarGrant(tc.scopes), errPartialCalendarGrant); got != tc.partial {
				t.Errorf("partial = %v, want %v", got, tc.partial)
			}
		})
	}
}

func TestOAuthCallbackReportsAPartialGrant(t *testing.T) {
	cipher, err := tokencrypt.New([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	const frontend = "https://freehire.me"
	h := newInboxHandlers(nil, nil, gmailsync.NewConnector("id", "secret", frontend), cipher, frontend, true, "")
	iss := auth.NewIssuer(testGmailSecret, time.Hour)
	token, err := iss.Issue(1, testTokenVersion)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	app.Get("/cb", auth.OptionalCookieAuth(iss, testVersions), func(c *fiber.Ctx) error {
		return h.runOAuthCallback(c, oauthCallbackFlow{
			name: "test", stateCookie: calendarStateCookieName,
			errorParam: "calendar_error", successQuery: "calendar=connected",
			exchange: func(context.Context, string) (string, []string, error) {
				return "refresh", []string{gmailsync.CalendarScope}, nil
			},
			persist: func(_ context.Context, _ int64, _ string, scopes []string) error {
				return checkCalendarGrant(scopes)
			},
		})
	})

	r := httptest.NewRequestWithContext(context.Background(), "GET", "/cb?state=abc&code=xyz", nil)
	r.Header.Set("Cookie", auth.CookieName+"="+token+"; "+calendarStateCookieName+"=abc")
	resp, err := app.Test(r, -1)
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	defer resp.Body.Close()
	if got, want := resp.Header.Get("Location"), frontend+"/my/integrations?calendar_error=partial"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

func TestInterviewSchedulingIsUnavailableOutsideThePilot(t *testing.T) {
	app, _ := newGmailCallbackAppWithScheduling(t, schedulingAccess{enabled: true, pilotUserID: 2})
	token, err := auth.NewIssuer(testGmailSecret, time.Hour).Issue(1, testTokenVersion)
	if err != nil {
		t.Fatal(err)
	}

	get := func(path string) *http.Response {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me/interview-scheduling"+path, nil)
		req.Header.Set("Cookie", auth.CookieName+"="+token)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	status := get("")
	defer status.Body.Close()
	var body struct{ Data map[string]bool }
	if status.StatusCode != fiber.StatusOK || status.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("status response = %d, cache policy = %q", status.StatusCode, status.Header.Get("Cache-Control"))
	}
	if err := json.NewDecoder(status.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"available", "enabled", "connected"} {
		if value, ok := body.Data[key]; !ok || value {
			t.Errorf("expected %s=false outside the pilot, got %v", key, body.Data)
		}
	}
	connect := get("/connect")
	defer connect.Body.Close()
	if connect.StatusCode != fiber.StatusNotFound || connect.Header.Get("Location") != "" {
		t.Fatalf("candidate outside the pilot got status %d with redirect %q", connect.StatusCode, connect.Header.Get("Location"))
	}
}
