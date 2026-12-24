package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientGetHTMLSurfacesWAFChallengeAsTypedError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// AWS-WAF Challenge action: a 202 carrying the challenge marker header and a
		// tiny challenge shell (never the real posting).
		w.Header().Set("x-amzn-waf-action", "challenge")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`<html><head><script>window.gokuProps={}</script></head><body></body></html>`))
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}

	node, err := c.GetHTML(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected a challenge error, got nil")
	}
	var chErr *ChallengeError
	if !errors.As(err, &chErr) {
		t.Fatalf("error = %v, want a *ChallengeError", err)
	}
	if node != nil {
		t.Error("expected nil node: the challenge shell must not be decoded as content")
	}
}

func TestClientDoesNotRetryWAFChallenge(t *testing.T) {
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("x-amzn-waf-action", "challenge")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}

	if _, err := c.GetHTML(context.Background(), srv.URL); err == nil {
		t.Fatal("expected a challenge error, got nil")
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1 (a challenge is not a transient failure)", attempts)
	}
}

// A Cloudflare challenge ("cf-mitigated: challenge") is a verdict on this client's fingerprint and
// IP, whatever status carries it. Workday's edge serves it as a 429, and read as a rate limit it
// held the host — up to a minute per refusal, across every request to it — and was retried into
// the same wall, which is how Workday's crawl collapsed from twice a day to a cycle of weeks. So a
// challenge holds nothing, is not retried on the same egress, and names itself.
func TestClientTreatsCloudflareChallengeAsRefusal(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var hits atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("cf-mitigated", "challenge")
				w.WriteHeader(status)
			}))
			defer srv.Close()
			backoff := newHostBackoff(time.Minute, time.Minute)
			c := &Client{httpClient: srv.Client(), maxRetries: 2, backoff: backoff}

			var out struct{}
			err := c.GetJSON(context.Background(), srv.URL, &out)
			var se *StatusError
			if !errors.As(err, &se) || se.Code != status || !se.Challenge {
				t.Fatalf("error = %v, want a *StatusError with code %d marked as a challenge", err, status)
			}
			if !strings.Contains(err.Error(), "Cloudflare challenge") {
				t.Errorf("error %q does not name the Cloudflare challenge", err)
			}
			if got := hits.Load(); got != 1 {
				t.Errorf("hits = %d, want 1 (a challenge is not retried on the same egress)", got)
			}
			u, _ := url.Parse(srv.URL)
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if err := backoff.wait(ctx, u.Host); err != nil {
				t.Errorf("the host is held after a challenge (wait: %v), want no hold", err)
			}
		})
	}
}

// The redirect target is the only thing a client that does not follow one gets out of it. An answer
// that is no redirect has none, whatever its Location header says.
func TestWithoutRedirectsReportsWhereOnePoints(t *testing.T) {
	for code, want := range map[int]string{http.StatusFound: "/873/cw/en-us/search", http.StatusForbidden: ""} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/873/cw/en-us/search")
			w.WriteHeader(code)
		}))
		defer srv.Close()
		if want != "" {
			want = srv.URL + want
		}

		c := withoutRedirects(&Client{httpClient: srv.Client()})
		err := c.GetJSON(context.Background(), srv.URL+"/873/cw/en/search/", &struct{}{})
		var answer *StatusError
		if !errors.As(err, &answer) || answer.Code != code || answer.Location != want {
			t.Errorf("err = %#v, want a %d with target %q", err, code, want)
		}
	}
}
