package main

import (
	"net/http"
	"time"

	"github.com/strelov1/freehire/internal/candidate/linkedinprofile"
	"github.com/strelov1/freehire/internal/platform/scraplingfetch"
)

// linkedInFetchTimeout bounds one profile fetch through the Scrapling tier, proxy retries
// included. The page answers in seconds; the bound keeps the read, with the model parse after
// it, under the gateway's 60 s.
const linkedInFetchTimeout = 25 * time.Second

// newLinkedInProfiles builds the onboarding's LinkedIn reader over the Scrapling fetch tier:
// its HTTP fetcher (Chrome's TLS fingerprint) through the service's rotating proxy, which is
// what LinkedIn serves the public profile page to (measured 2026-12-09). Nil, with no error,
// when the tier is not configured.
func newLinkedInProfiles(serviceURL, token string) (*linkedinprofile.Fetcher, error) {
	if serviceURL == "" || token == "" {
		return nil, nil
	}
	tr, err := scraplingfetch.New(scraplingfetch.Config{URL: serviceURL, Token: token}, scraplingfetch.ModeHTTP, true, linkedInFetchTimeout)
	if err != nil {
		return nil, err
	}
	// Neither the service nor this client follows a redirect: the fetcher gets the 3xx and
	// follows only one to another public profile, never the sign-in wall or another site.
	client := &http.Client{
		Transport:     tr,
		Timeout:       linkedInFetchTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return linkedinprofile.NewFetcher(client), nil
}
