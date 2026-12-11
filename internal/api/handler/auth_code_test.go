package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/identity/accounts"
)

func TestSignInCodeErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{accounts.ErrInvalidEmail, fiber.StatusBadRequest, ""},
		{accounts.ErrTooManyCodes, fiber.StatusTooManyRequests, "too_many_codes"},
		{accounts.ErrAccountSuspended, fiber.StatusForbidden, "account_suspended"},
		{accounts.ErrResendTooSoon, fiber.StatusTooManyRequests, ""},
	} {
		got := signInCodeError(tc.err)
		var ce *codedError
		var fe *fiber.Error
		switch {
		case errors.As(got, &ce):
			if ce.status != tc.status || ce.code != tc.code {
				t.Errorf("%v -> %d %q, want %d %q", tc.err, ce.status, ce.code, tc.status, tc.code)
			}
		case errors.As(got, &fe):
			if fe.Code != tc.status || tc.code != "" {
				t.Errorf("%v -> %d (uncoded), want %d %q", tc.err, fe.Code, tc.status, tc.code)
			}
		default:
			t.Errorf("%v -> %v, want an HTTP error", tc.err, got)
		}
	}
}

// A deployment with no mail transport answers the request like any other, as forgot does.
func TestRequestSignInCodeWithoutMailAnswersAccepted(t *testing.T) {
	h := &authHandlers{accounts: accounts.New(nil, nil)}
	req := &apigen.AuthSignInCodeRequest{Email: apigen.NewOptString("someone@example.test")}
	if err := h.RequestSignInCode(context.Background(), req); err != nil {
		t.Fatalf("RequestSignInCode without mail = %v, want nil (202)", err)
	}
}

func TestSignInWithCodeRefusesBadBodies(t *testing.T) {
	h := &authHandlers{accounts: accounts.New(nil, nil)}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	app.Post("/verify", refuseEncodedBodyMW, h.SignInWithCode)

	for _, tc := range []struct {
		name, encoding, body string
		want                 int
	}{
		{"encoded", "gzip", `{"email":"a@example.test","code":"123456"}`, fiber.StatusUnsupportedMediaType},
		{"malformed", "", `{`, fiber.StatusBadRequest},
	} {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/verify", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		if tc.encoding != "" {
			req.Header.Set("Content-Encoding", tc.encoding)
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s body: status %d, want %d", tc.name, resp.StatusCode, tc.want)
		}
	}
}
