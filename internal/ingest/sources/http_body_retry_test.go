package sources

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientRetriesOnEmptyBodyThenSucceeds(t *testing.T) {
	// A 2xx with a genuinely empty body decodes as io.EOF — the same shape a dropped
	// connection produces — so it must be retried like a 5xx rather than failing outright.
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 2 {
			return // 200 with no body written at all
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}

	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.GetJSON(context.Background(), srv.URL, &out); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if !out.OK {
		t.Error("expected ok=true after an empty-body retry")
	}
	if attempts != 2 {
		t.Errorf("attempts = %d, want 2 (empty body then 200)", attempts)
	}
}

func TestClientEmptyBodyExhaustsRetryBudget(t *testing.T) {
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++ // every attempt answers 200 with no body
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}

	var out struct {
		OK bool `json:"ok"`
	}
	err := c.GetJSON(context.Background(), srv.URL, &out)
	if err == nil {
		t.Fatal("expected error when every attempt returns an empty body")
	}
	if attempts != 3 {
		t.Errorf("attempts = %d, want 3 (maxRetries=2 + initial)", attempts)
	}
	if !strings.Contains(err.Error(), srv.URL) {
		t.Errorf("error %q does not name the URL %q", err.Error(), srv.URL)
	}
}

// partialJSON answers 200 with a Content-Length the body never reaches: the headers and the
// first bytes arrive, so client.Do succeeds and the failure surfaces in decode.
func partialJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", "100")
	_, _ = w.Write([]byte(`{"ok":`))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// resetMidBody answers 200 with a Content-Length the body never reaches, then closes the
// connection with a reset once the client has had time to read the headers.
func resetMidBody(t *testing.T, w http.ResponseWriter, partial string) {
	t.Helper()
	w.Header().Set("Content-Length", "1000")
	_, _ = w.Write([]byte(partial))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	time.Sleep(50 * time.Millisecond)
	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		t.Errorf("hijack: %v", err)
		return
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetLinger(0) // close with a reset, not a FIN
	}
	_ = conn.Close()
}

func TestClientRetriesABodyTheConnectionResetMidRead(t *testing.T) {
	// A reset after the headers fails inside decode, not client.Do; it is the same dropped
	// connection a failed Do is, so it must be retried rather than fail the request.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) > 1 {
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		resetMidBody(t, w, `{"ok":`)
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.GetJSON(context.Background(), srv.URL, &out); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if !out.OK || attempts.Load() != 2 {
		t.Errorf("ok = %v after %d attempts, want true after 2 (reset mid-body, then 200)", out.OK, attempts.Load())
	}
}

func TestClientRetriesABodyThatTimedOutMidRead(t *testing.T) {
	// The client timeout covers the body too: a page that stalls mid-body is retried like one
	// that never answered.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) > 1 {
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		partialJSON(w)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()

	c := &Client{httpClient: &http.Client{Timeout: 300 * time.Millisecond}, maxRetries: 2}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.GetJSON(context.Background(), srv.URL, &out); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if !out.OK || attempts.Load() != 2 {
		t.Errorf("ok = %v after %d attempts, want true after 2 (stalled body, then 200)", out.OK, attempts.Load())
	}
}

func TestClientDoesNotRetryABodyItsContextCutOff(t *testing.T) {
	// The caller's deadline ending mid-body is no dropped connection: the decode error is
	// returned at once instead of spending the retry budget on a context that has ended.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		partialJSON(w)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	c := &Client{httpClient: srv.Client(), maxRetries: 2}
	var out struct {
		OK bool `json:"ok"`
	}
	err := c.GetJSON(ctx, srv.URL, &out)
	if err == nil || !strings.Contains(err.Error(), "sources: decode") {
		t.Fatalf("err = %v, want the decode error itself", err)
	}
	if attempts.Load() != 1 {
		t.Errorf("attempts = %d, want 1", attempts.Load())
	}
}

func TestClientMalformedBodyIsNotRetried(t *testing.T) {
	// A non-empty but malformed body is a real, persistent parse failure (e.g. a genuine XML
	// syntax error) — never the "dropped mid-stream" shape an empty body is, so it must fail
	// immediately rather than spending the retry budget on a document that will not change.
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		_, _ = w.Write([]byte(`{"ok": tru`)) // present, non-empty, invalid JSON
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}

	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.GetJSON(context.Background(), srv.URL, &out); err == nil {
		t.Fatal("expected error on a malformed body")
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1 (malformed body must not be retried)", attempts)
	}
}

func TestClientRetryOfABrokenJSONBodyStartsFromAnEmptyTarget(t *testing.T) {
	// Items the broken answer carried before the reset must not survive into the retry's.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) > 1 {
			_, _ = w.Write([]byte(`{"items":[1,2,3]}`))
			return
		}
		resetMidBody(t, w, `{"items":[1,2,`)
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}
	var out struct {
		Items []int `json:"items"`
	}
	if err := c.GetJSON(context.Background(), srv.URL, &out); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if !slices.Equal(out.Items, []int{1, 2, 3}) {
		t.Errorf("items = %v, want [1 2 3]", out.Items)
	}
}

func TestClientDoesNotRetryABrokenXMLBody(t *testing.T) {
	// encoding/xml fills the target as it streams, so a retry would decode the next answer on top
	// of the items the broken one left: an XML body the network broke off fails at once.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		resetMidBody(t, w, `<feed><item>1</item><item>`)
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}
	var out struct {
		Items []string `xml:"item"`
	}
	if err := c.GetXML(context.Background(), srv.URL, &out); err == nil {
		t.Fatal("expected an error for a broken XML body")
	}
	if attempts.Load() != 1 {
		t.Errorf("attempts = %d, want 1", attempts.Load())
	}
}

func TestClientDoesNotRetryABrokenBodyOnTheRefusalEgress(t *testing.T) {
	// The refusal fallback gets one turn; a body it fails to deliver does not buy it another.
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer direct.Close()
	var viaFallback atomic.Int32
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		viaFallback.Add(1)
		resetMidBody(t, w, `{"ok":`)
	}))
	defer fallback.Close()
	fallbackURL, err := url.Parse(fallback.URL)
	if err != nil {
		t.Fatal(err)
	}
	refusal := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Host = fallbackURL.Host
		return http.DefaultTransport.RoundTrip(r)
	})}

	c := &Client{httpClient: direct.Client(), refusalClient: refusal, maxRetries: 2}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.GetJSON(context.Background(), direct.URL, &out); err == nil {
		t.Fatal("expected an error when the fallback's body breaks off")
	}
	if viaFallback.Load() != 1 {
		t.Errorf("fallback attempts = %d, want 1", viaFallback.Load())
	}
}

func TestClientNoContentAfterABrokenAnswerReportsNothingFound(t *testing.T) {
	// The retry's 204 is the answer: the broken 200 before it must not leave found set.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) > 1 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		resetMidBody(t, w, `{"ok":`)
	}))
	defer srv.Close()

	c := &Client{httpClient: srv.Client(), maxRetries: 2}
	var out struct {
		OK bool `json:"ok"`
	}
	found, err := c.GetJSONOrNoContent(context.Background(), srv.URL, nil, &out)
	if err != nil {
		t.Fatalf("GetJSONOrNoContent: %v", err)
	}
	if found || attempts.Load() != 2 {
		t.Errorf("found = %v after %d attempts, want false after 2 (broken 200, then 204)", found, attempts.Load())
	}
}
