package sources

import (
	"net/http"
	"strings"
	"testing"
)

func TestCrawlRegistryRequiresCompleteCredentialPairs(t *testing.T) {
	providers := []struct {
		name      string
		idEnv     string
		secretEnv string
	}{
		{"adzuna", "ADZUNA_APP_ID", "ADZUNA_APP_KEY"},
		{"careerjet", "CAREERJET_API_KEY", "CAREERJET_USER_IP"},
		{"francetravail", "FRANCE_TRAVAIL_CLIENT_ID", "FRANCE_TRAVAIL_CLIENT_SECRET"},
	}
	cases := []struct {
		name string
		id   string
		key  string
		want bool
	}{
		{name: "id_only", id: "test-id"},
		{name: "secret_only", key: "test-secret"},
		{name: "complete", id: "test-id", key: "test-secret", want: true},
	}

	for _, provider := range providers {
		t.Run(provider.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					t.Setenv(provider.idEnv, tc.id)
					t.Setenv(provider.secretEnv, tc.key)

					_, registered := All(NewClient())[provider.name]
					if registered != tc.want {
						t.Errorf("All(client) registered %q = %t, want %t", provider.name, registered, tc.want)
					}
				})
			}
		})
	}
}

func TestCrawlRegistryRequiresJoobleKey(t *testing.T) {
	for key, want := range map[string]bool{"": false, "test-key": true} {
		t.Setenv("JOOBLE_API_KEY", key)
		if _, registered := All(NewClient())["jooble"]; registered != want {
			t.Errorf("All(client) registered jooble with key %q = %t, want %t", key, registered, want)
		}
	}
}

func TestCrawlRegistryRequiresWantapplyKey(t *testing.T) {
	for key, want := range map[string]bool{"": false, "test-key": true} {
		t.Setenv("WANTAPPLY_API_KEY", key)
		if _, registered := All(NewClient())["wantapply"]; registered != want {
			t.Errorf("All(client) registered wantapply with key %q = %t, want %t", key, registered, want)
		}
	}
}

// The partner key goes in a custom header, which net/http would forward to a redirect's target.
func TestWantapplyKeyNeverFollowsARedirect(t *testing.T) {
	t.Setenv("WANTAPPLY_API_KEY", "test-key")
	for _, target := range []string{"https://elsewhere.example/jobs", "http://api.wantapply.com/jobs"} {
		var asked []string
		c := &Client{httpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			asked = append(asked, r.URL.String())
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {target}}, Body: http.NoBody, Request: r}, nil
		})}}
		if _, err := All(c)["wantapply"].Fetch(t.Context(), CompanyEntry{}); err == nil {
			t.Errorf("redirect to %s: Fetch succeeded", target)
		}
		if len(asked) != 1 || !strings.HasPrefix(asked[0], "https://api.wantapply.com/") {
			t.Errorf("redirect to %s: requests = %v, want only the feed", target, asked)
		}
	}
}

// Workday's Cloudflare edge challenges the plain Go TLS fingerprint on most of its data centers
// (wd1, wd5, wd103 answered 429 "cf-mitigated: challenge" to nearly every listing request from the
// crawl host in December 2026), so the crawl must ride the Chrome-fingerprint transport.
func TestWorkdayRidesTheFingerprintTransport(t *testing.T) {
	src := All(NewClient())["workday"]
	wd, ok := src.(workday)
	if !ok {
		t.Fatalf("All(client)[workday] = %T, want workday", src)
	}
	if _, fp := wd.http.(*fingerprintHTTP); !fp {
		t.Errorf("workday transport = %T, want *fingerprintHTTP", wd.http)
	}
}

// These pace every request or count it against a quota, so the client must not repeat one on its own.
func TestSelfPacedSourcesSendARequestOnce(t *testing.T) {
	c := NewClient()
	for provider, got := range map[string]any{
		"jobkorea":      proxiedProviders["jobkorea"](c).(jobkorea).http,
		"clearancejobs": proxiedProviders["clearancejobs"](c).(clearancejobs).http,
		"bairesdev":     All(c)["bairesdev"].(bairesdev).api,
	} {
		if client, ok := got.(*Client); !ok || client.maxRetries != 0 {
			t.Errorf("%s reads through %T, want a client without retries", provider, got)
		}
	}
}
