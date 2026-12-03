package handler

import (
	"maps"
	"strings"
	"testing"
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
		if got := checkoutMeta(c.source, c.from); !maps.Equal(got, c.want) {
			t.Errorf("checkoutMeta(%q, %q) = %v, want %v", c.source, c.from, got, c.want)
		}
	}
}
