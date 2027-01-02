package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/scraplingfetch"
	"golang.org/x/net/html"
)

// These sites refuse some of the proxy's exits and serve the rest, so a refused page or sitemap is
// asked for again. The service refuses each one a few times and then says it is gone: a crawl that
// asked again ends on the 404. A paced site is refused once more than its burst covers, so the last
// ask has to wait for the site's own pause.
func TestChallengedSitesAreAskedAgain(t *testing.T) {
	for _, tc := range []struct {
		name     string
		source   Source
		refusals int
		pause    time.Duration
	}{
		{"bayt", NewBayt(nil), 1, 0},
		{"echojobs", NewEchoJobs(nil), 1, 0},
		{"gulftalent", NewGulfTalent(nil), 1, 0},
		{"halyk", NewHalyk(nil), 1, 0},
		{"occ", NewOCC(nil), 1, 0},
		{"skipthedrive", NewSkipTheDrive(nil), 1, skipthedriveRequestInterval},
		{"spainjobs", NewSpainJobs(nil), 1, 0},
		{"startupjobs", NewStartupJobs(nil, nil, nil, 0), startupjobsDetailBurst, startupjobsDetailInterval},
		{"tenstreet", NewTenstreet(nil), tenstreetRequestBurst, tenstreetRequestInterval},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var answers []int
			for range tc.refusals {
				answers = append(answers, http.StatusForbidden)
			}
			service, asks := scraplingAnswers(t, append(answers, http.StatusNotFound)...)
			t.Setenv("SCRAPLING_FETCH_URL", service)
			t.Setenv("SCRAPLING_FETCH_TOKEN", "tok")
			registry := map[string]Source{tc.name: tc.source}
			if err := ApplyScraplingEgress(registry); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			_, err := registry[tc.name].Fetch(t.Context(), CompanyEntry{Board: "774"})
			var status *StatusError
			if !errors.As(err, &status) || status.Code != http.StatusNotFound || asks.Load() != int64(tc.refusals+1) {
				t.Errorf("Fetch asked %d times and ended on %v, want %d asks and the 404", asks.Load(), err, tc.refusals+1)
			}
			if took := time.Since(start); took < tc.pause {
				t.Errorf("%d asks took %v, want the site's pause of %v before the last", asks.Load(), took, tc.pause)
			}
		})
	}
}

func TestNextExitAsksUntilServed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answers []int
		asks    int64
		want    int // the status the page ends on, 0 for a served page
	}{
		{"served on the third ask", []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusOK}, 3, 0},
		{"refused by every exit", []int{http.StatusForbidden}, nextExitAsks, http.StatusForbidden},
		{"gone", []int{http.StatusGone}, 1, http.StatusGone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, asks := scraplingAnswers(t, tc.answers...)
			c, err := newScraplingClient(scraplingfetch.Config{URL: service, Token: "tok"}, scraplingRoute{scraplingfetch.ModeHTTP, true})
			if err != nil {
				t.Fatal(err)
			}
			_, err = nextExit{c}.GetHTML(t.Context(), "https://www.bayt.com/en/uae/jobs/?page=7")
			got := 0
			var status *StatusError
			if errors.As(err, &status) {
				got = status.Code
			}
			if got != tc.want || (err == nil) != (tc.want == 0) || asks.Load() != tc.asks {
				t.Errorf("asked %d times and ended on %v, want %d asks and status %d", asks.Load(), err, tc.asks, tc.want)
			}
		})
	}
}

// An address that never answers holds its ask until the client gives up, and a 429 to another page
// holds the ask before it starts. A page that meets only that must end inside the time a run keeps
// free at its end, or it takes the run with it.
func TestNextExitEndsInsideTheRunsMargin(t *testing.T) {
	for name, hold := range map[string]time.Duration{"silent": 0, "silent and held": hostBackoffMax} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				_, err := nextExit{silentSite{hold}}.GetHTML(t.Context(), "https://startup.jobs/a-posting")
				if took := time.Since(start); err == nil || took <= scraplingHTTPTimeout+hold || took >= startupjobsDeadlineMargin {
					t.Errorf("gave up after %v with %v, want more than one ask and an end inside %v", took, err, startupjobsDeadlineMargin)
				}
			})
		})
	}
}

// silentSite holds every request for hold and then for as long as the fetch client waits, and
// fails it.
type silentSite struct{ hold time.Duration }

func (s silentSite) GetHTMLResolved(ctx context.Context, _ string) (*html.Node, string, error) {
	select {
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case <-time.After(s.hold + scraplingHTTPTimeout):
		return nil, "", context.DeadlineExceeded
	}
}

// scraplingAnswers starts a fetch service that answers one status per ask, the last one for good,
// and counts the asks.
func scraplingAnswers(t *testing.T, statuses ...int) (string, *atomic.Int64) {
	t.Helper()
	asks := new(atomic.Int64)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		status := statuses[min(int(asks.Add(1)), len(statuses))-1]
		_ = json.NewEncoder(w).Encode(map[string]any{"status": status})
	}))
	t.Cleanup(service.Close)
	return service.URL, asks
}
