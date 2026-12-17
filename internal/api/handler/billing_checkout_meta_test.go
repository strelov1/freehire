package handler

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// TestCheckoutMeta: paths and hosts reach the provider; a query string or free text does not.
func TestCheckoutMeta(t *testing.T) {
	cases := []struct {
		source, from string
		want         map[string]string
	}{
		{"/pricing", "/assistant", map[string]string{"checkout_source": "/pricing", "checkout_from": "/assistant"}},
		{"/my/plan", "chatgpt.com", map[string]string{"checkout_source": "/my/plan", "checkout_from": "chatgpt.com"}},
		{"", "", map[string]string{}},
		{"/pricing?token=abc", "a b@c.d", map[string]string{}},
		{"/" + strings.Repeat("a", 200), "/jobs", map[string]string{"checkout_from": "/jobs"}},
	}
	for _, c := range cases {
		if got := checkoutMeta(c.source, c.from, gaIDs{}); !maps.Equal(got, c.want) {
			t.Errorf("checkoutMeta(%q, %q) = %v, want %v", c.source, c.from, got, c.want)
		}
	}
}

func TestCheckoutMetaKeepsTheBuyersAnalyticsIDs(t *testing.T) {
	got := checkoutMeta("/pricing", "", gaIDs{client: "123.456", session: "1700000000"})
	want := map[string]string{"checkout_source": "/pricing", "ga_client_id": "123.456", "ga_session_id": "1700000000"}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// A session id without a client id is useless to analytics and is not kept.
	if got := checkoutMeta("", "", gaIDs{session: "1700000000"}); len(got) != 0 {
		t.Errorf("session without client kept: %v", got)
	}
}

// markGAIDs reads the ids from the request's own cookies, only while purchases are reported.
func TestMarkGAIDsReadsTheBuyersCookies(t *testing.T) {
	read := func(h *billingHandlers) gaIDs {
		var got gaIDs
		app := fiber.New()
		app.Post("/checkout", h.markGAIDs, func(c *fiber.Ctx) error {
			got = gaIDsOf(c.Context())
			return c.SendStatus(fiber.StatusNoContent)
		})
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/checkout", nil)
		req.Header.Set("Cookie", "_ga=GA1.1.1234567890.1700000000; _ga_6P1PZ719T0=GS2.1.s1700001111$o1$g1")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return got
	}
	if got := read(&billingHandlers{gaMeasurementID: "G-6P1PZ719T0"}); got != (gaIDs{client: "1234567890.1700000000", session: "1700001111"}) {
		t.Errorf("got %+v", got)
	}
	if got := read(&billingHandlers{}); got != (gaIDs{}) {
		t.Errorf("collected ids while GA4 is not configured: %+v", got)
	}
}
