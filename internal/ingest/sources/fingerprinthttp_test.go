package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

// TestFingerprintHTTPBlocksInternalTarget drives the real fingerprintHTTP wrapper (tls-client over
// the SSRF-guarded dialer) at a loopback target and asserts it is refused. This locks the SSRF
// contract through the actual fingerprint transport — the durable protection against a future
// tls-client upgrade silently changing its dial path — and covers the wrapper's error path without
// any real network. No external egress: the guard's Control hook rejects the address before a
// connection is attempted.
func TestFingerprintHTTPBlocksInternalTarget(t *testing.T) {
	c, err := newFingerprintHTTP()
	if err != nil {
		t.Fatalf("newFingerprintHTTP: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var v struct{}
	err = c.GetXML(ctx, "http://127.0.0.1:9/x", &v)
	if err == nil {
		t.Fatal("expected fingerprintHTTP to refuse a loopback target, got nil error")
	}
	if !strings.Contains(err.Error(), "blocked") {
		t.Errorf("error %q does not mention the SSRF block", err)
	}
}

// unguardedFingerprintHTTP is the Chrome-fingerprint transport without the SSRF-guarded dialer, so
// a test can point it at a loopback httptest server that newFingerprintHTTP refuses by design.
func unguardedFingerprintHTTP(t *testing.T) *fingerprintHTTP {
	t.Helper()
	client, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(),
		tls_client.WithTimeoutSeconds(5), tls_client.WithClientProfile(profiles.Chrome_144))
	if err != nil {
		t.Fatalf("build tls-client: %v", err)
	}
	return &fingerprintHTTP{client: client}
}

// A refusal reaches the adapters as the shared client's *StatusError on a POST exactly as on a
// GET: workday's retry reads the status through isRateLimited, and its listing is POST-only. A
// Cloudflare challenge also names itself, so a board's last error does not pass for a rate limit.
func TestFingerprintHTTPRefusalIsTypedStatusError(t *testing.T) {
	for _, tc := range []struct {
		name      string
		header    string
		challenge bool
	}{
		{name: "rate limit"},
		{name: "cloudflare challenge", header: "challenge", challenge: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.header != "" {
					w.Header().Set("cf-mitigated", tc.header)
				}
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			defer srv.Close()
			fp := unguardedFingerprintHTTP(t)

			var v struct{}
			calls := map[string]error{
				http.MethodGet:  fp.GetJSON(context.Background(), srv.URL+"/job", &v),
				http.MethodPost: fp.PostJSON(context.Background(), srv.URL+"/jobs", map[string]any{}, &v),
			}
			for method, err := range calls {
				var se *StatusError
				if !errors.As(err, &se) {
					t.Fatalf("%s error = %v, want a *StatusError", method, err)
				}
				if se.Method != method || se.Code != http.StatusTooManyRequests || se.Challenge != tc.challenge {
					t.Errorf("%s error = %+v, want method %s, code 429, challenge %v", method, *se, method, tc.challenge)
				}
				if !isRateLimited(err) {
					t.Errorf("%s: isRateLimited(%v) = false, want the 429 still retried", method, err)
				}
				if got := strings.Contains(err.Error(), "Cloudflare challenge"); got != tc.challenge {
					t.Errorf("%s message %q names a Cloudflare challenge = %v, want %v", method, err, got, tc.challenge)
				}
			}
		})
	}
}
