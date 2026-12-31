package search

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// During a blue-green SearchDB upgrade every producer sends its release name, and
// the queue consumer its epoch or fence token, to the rollout gateway.

// releaseHeader and readHeader are rollout.ReleaseHeader and rollout.ReadHeader;
// this package does not import rollout.
const (
	releaseHeader = "X-SearchDB-Release"
	readHeader    = "X-SearchDB-Read"
)

type rolloutHeaderKey struct{}

// WithRolloutHeader adds a gateway header to every engine request made with ctx.
func WithRolloutHeader(ctx context.Context, name, value string) context.Context {
	headers := http.Header{}
	if existing, ok := ctx.Value(rolloutHeaderKey{}).(http.Header); ok {
		headers = existing.Clone()
	}
	headers.Set(name, value)
	return context.WithValue(ctx, rolloutHeaderKey{}, headers)
}

// pinWriter keeps a maintenance read on the writer during a blue-green upgrade,
// where the gateway could otherwise answer it from the candidate.
func pinWriter(ctx context.Context) context.Context {
	if os.Getenv("FREEHIRE_SEARCHDB_RELEASE") == "" {
		return ctx
	}
	return WithRolloutHeader(ctx, readHeader, "writer")
}

// pinned reports a request that names its route in headers, which the native
// protocol cannot carry.
func pinned(ctx context.Context) bool {
	_, ok := ctx.Value(rolloutHeaderKey{}).(http.Header)
	return ok
}

// ApplyRolloutHeaders sets the producer identity on a hand-built engine request.
func ApplyRolloutHeaders(req *http.Request) {
	if release := os.Getenv("FREEHIRE_SEARCHDB_RELEASE"); release != "" {
		req.Header.Set(releaseHeader, release)
	}
	if headers, ok := req.Context().Value(rolloutHeaderKey{}).(http.Header); ok {
		for name, values := range headers {
			req.Header[name] = values
		}
	}
}

type rolloutTransport struct{ base http.RoundTripper }

func (t rolloutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	_, set := req.Context().Value(rolloutHeaderKey{}).(http.Header)
	if !set && os.Getenv("FREEHIRE_SEARCHDB_RELEASE") == "" {
		return t.base.RoundTrip(req)
	}
	// A RoundTripper must not modify the caller's request.
	req = req.Clone(req.Context())
	ApplyRolloutHeaders(req)
	return t.base.RoundTrip(req)
}

// A generation older than the request cannot be told apart from a current one,
// so each cached answer asks anew. A hung gateway costs at most this.
const rolloutTimeout = 500 * time.Millisecond

var rolloutClient = &http.Client{Timeout: rolloutTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// RolloutGeneration asks the SearchDB gateway named by FREEHIRE_SEARCHDB_ROLLOUT
// (its /rollout URL) for the generation of what it serves now. It changes with
// every handoff, share step, withdrawal and hidden job, so an answer cached
// under it never outlives any of them. Without a gateway it returns "" and
// true; ok is false when the gateway cannot be asked.
func RolloutGeneration(ctx context.Context) (generation string, ok bool) {
	endpoint := os.Getenv("FREEHIRE_SEARCHDB_ROLLOUT")
	if endpoint == "" {
		return "", true
	}
	// The API reads SearchDB with its own key; workers with MEILI_MASTER_KEY.
	generation, err := rolloutGeneration(ctx, endpoint, cmp.Or(os.Getenv("FREEHIRE_SEARCHDB_KEY"), os.Getenv("MEILI_MASTER_KEY")))
	if err != nil {
		if !rolloutFailing.Swap(true) {
			log.Printf("search: SearchDB rollout generation is unavailable, caches are bypassed: %v", err)
		}
		return "", false
	}
	rolloutFailing.Store(false)
	return generation, true
}

var rolloutFailing atomic.Bool

func rolloutGeneration(ctx context.Context, endpoint, key string) (string, error) {
	if _, err := url.ParseRequestURI(endpoint); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil) //nolint:gosec // the operator's FREEHIRE_SEARCHDB_ROLLOUT
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := rolloutClient.Do(req) //nolint:gosec // the operator's FREEHIRE_SEARCHDB_ROLLOUT
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var status struct {
		Generation string `json:"generation"`
	}
	if resp.StatusCode != http.StatusOK {
		return "", errors.New(resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return "", err
	}
	if status.Generation == "" {
		return "", errors.New("the gateway reports no generation")
	}
	return status.Generation, nil
}
