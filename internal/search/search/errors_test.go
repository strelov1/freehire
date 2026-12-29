package search

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/meilisearch/meilisearch-go"

	"github.com/strelov1/freehire/internal/dict/skillvec"
)

// A 400 from Meilisearch is the engine rejecting a malformed query or filter —
// the request's fault. isBadRequest must single it out so Search can tag it with
// ErrBadQuery (which handlers map to 400 and do not report), while transport
// failures and other status codes stay unexpected faults.
func TestIsBadRequest(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"meili 400 is a bad request", &meilisearch.Error{StatusCode: http.StatusBadRequest}, true},
		{"wrapped meili 400 is a bad request", fmt.Errorf("search: query: %w", &meilisearch.Error{StatusCode: http.StatusBadRequest}), true},
		{"meili 500 is not a bad request", &meilisearch.Error{StatusCode: http.StatusInternalServerError}, false},
		{"non-meili error is not a bad request", errors.New("context canceled"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isBadRequest(tt.err); got != tt.want {
				t.Errorf("isBadRequest = %v, want %v", got, tt.want)
			}
		})
	}
}

// A full search queue answers 503 and a query that timed out in it 408: queryErr must tag
// both ErrBusy (503 + Retry-After, not reported) and leave other engine failures untagged faults.
func TestQueryErrTagsAFullSearchQueueAsBusy(t *testing.T) {
	ctx := context.Background()
	for _, code := range []int{http.StatusServiceUnavailable, http.StatusRequestTimeout} {
		busy := &meilisearch.Error{StatusCode: code}
		if err := queryErr(ctx, "search: query", busy); !errors.Is(err, ErrBusy) || errors.Is(err, ErrBadQuery) {
			t.Errorf("%d: err = %v, want ErrBusy only", code, err)
		}
	}
	if err := queryErr(ctx, "search: query", &meilisearch.Error{StatusCode: http.StatusInternalServerError}); errors.Is(err, ErrBusy) {
		t.Errorf("500: err = %v, want no ErrBusy", err)
	}
}

// A sitemap page read during a search-queue stall is a busy engine, not a fault, but a 400 on
// the sitemap's own filter stays an untagged fault. An engine that is down is neither.
func TestEngineErrTagsABusyAndAnUnreachableEngine(t *testing.T) {
	down := func(code meilisearch.ErrCode) error {
		return (&meilisearch.Error{}).WithErrCode(code, errors.New("connection refused"))
	}
	for _, tt := range []struct {
		name string
		err  error
		want error // nil: an untagged fault
	}{
		{"503", &meilisearch.Error{StatusCode: http.StatusServiceUnavailable}, ErrBusy},
		{"408", &meilisearch.Error{StatusCode: http.StatusRequestTimeout}, ErrBusy},
		{"refused connection", down(meilisearch.CommunicationError), ErrUnreachable},
		{"timeout", down(meilisearch.TimeoutError), ErrUnreachable},
		{"reply cut short", fmt.Errorf("read: %w", io.ErrUnexpectedEOF), ErrUnreachable},
		{"502", &meilisearch.Error{StatusCode: http.StatusBadGateway}, ErrUnreachable},
		{"400", &meilisearch.Error{StatusCode: http.StatusBadRequest}, nil},
		{"500", &meilisearch.Error{StatusCode: http.StatusInternalServerError}, nil},
	} {
		err := engineErr(t.Context(), "search: sitemap page", tt.err)
		for _, tag := range []error{ErrBusy, ErrUnreachable, ErrBadQuery} {
			if errors.Is(err, tag) != errors.Is(tt.want, tag) {
				t.Errorf("%s: err = %v, want tag %v", tt.name, err, tt.want)
			}
		}
		if !errors.Is(err, tt.err) {
			t.Errorf("%s: %v lost its cause", tt.name, err)
		}
	}
}

// An engine that cannot be reached or cannot answer is not a verdict on the documents sent to
// it, so IsUnavailable must single it out for queue workers that otherwise charge an attempt.
func TestIsUnavailable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"communication error", &meilisearch.Error{ErrCode: meilisearch.CommunicationError}, true},
		{"timeout error", &meilisearch.Error{ErrCode: meilisearch.TimeoutError}, true},
		{"max retries exceeded", &meilisearch.Error{ErrCode: meilisearch.MaxRetriesExceeded}, true},
		{"wrapped communication error", fmt.Errorf("search: index documents: %w", &meilisearch.Error{ErrCode: meilisearch.CommunicationError}), true},
		{"502", &meilisearch.Error{StatusCode: http.StatusBadGateway}, true},
		{"wrapped 503", fmt.Errorf("search: index documents: %w", &meilisearch.Error{StatusCode: http.StatusServiceUnavailable}), true},
		{"504", &meilisearch.Error{StatusCode: http.StatusGatewayTimeout}, true},
		{"408 for a body cut short", &meilisearch.Error{StatusCode: http.StatusRequestTimeout}, true},
		{"400 is a rejection", &meilisearch.Error{StatusCode: http.StatusBadRequest}, false},
		{"413 is a rejection", &meilisearch.Error{StatusCode: http.StatusRequestEntityTooLarge}, false},
		{"500 is not unavailability", &meilisearch.Error{StatusCode: http.StatusInternalServerError}, false},
		{"plain error", errors.New("search: task 7 failed: invalid document"), false},
		{"nil", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsUnavailable(tt.err); got != tt.want {
				t.Errorf("IsUnavailable = %v, want %v", got, tt.want)
			}
		})
	}
}

// The SDK returns the read error of a reply that broke off as it is, without the status.
func TestIsUnavailableForAReplyCutShort(t *testing.T) {
	for name, reset := range map[string]bool{"closed": false, "reset": true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = io.WriteString(conn, "HTTP/1.1 202 Accepted\r\nContent-Length: 100\r\n\r\n{\"taskUid\":")
			if reset {
				time.Sleep(50 * time.Millisecond) // the client has read the start by then
				_ = conn.(*net.TCPConn).SetLinger(0)
			}
			_ = conn.Close()
		}))
		if err := NewClient(srv.URL, "key").DeleteJobs(t.Context(), []int64{1}); !IsUnavailable(err) {
			t.Errorf("a reply cut short, connection %s: %v", name, err)
		}
		srv.Close()
	}
}

// A search by skills first asks the engine how wide its vectors are, and that call can be the one that fails.
func TestSearchBySkillsReportsAnUnreachableEngine(t *testing.T) {
	c := NewClient("http://127.0.0.1:1", "key") // nothing listens on port 1
	params := SearchParams{Vector: make([]float32, skillvec.Dimensions)}
	if _, err := c.Search(t.Context(), params); !errors.Is(err, ErrUnreachable) {
		t.Errorf("err = %v, want ErrUnreachable", err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Search(gone, params); !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnreachable) {
		t.Errorf("err = %v, want context.Canceled only", err)
	}
}

// A width cached before a swap makes the engine reject the vector. When it then breaks down before it
// says how wide the vectors are now, the client's query was not at fault.
func TestSearchBySkillsReportsAnEngineLostAfterARejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			panic(http.ErrAbortHandler) // drops the connection
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"invalid vector dimensions","code":"invalid_vector_dimensions"}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "key")
	c.skillWidth.Store(&liveSkillWidth{dimensions: skillvec.Dimensions, expires: time.Now().Add(time.Minute)})
	_, err := c.Search(t.Context(), SearchParams{Vector: make([]float32, skillvec.Dimensions)})
	if !errors.Is(err, ErrUnreachable) || errors.Is(err, ErrBadQuery) {
		t.Errorf("err = %v, want ErrUnreachable only", err)
	}
}
