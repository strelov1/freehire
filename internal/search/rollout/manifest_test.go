package rollout

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestManifestRejectsAmbiguousRoutes(t *testing.T) {
	const entry = `{"http":"http://engine","native":"engine:9000","keyEnv":"ROLLOUT_TEST_KEY"}`
	path := filepath.Join(t.TempDir(), "manifest.json")
	if _, err := ReadManifest(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	for _, data := range []string{
		`{"releases":{}}`, `{"releases":{"a":{}}}`,
		`{"releases":{"a/b":` + entry + `}}`,
		`{"releases":{"A":` + entry + `}}`,
		`{"releases":{"release.v2":` + entry + `}}`,
		`{"releases":{"` + strings.Repeat("a", 33) + `":` + entry + `}}`,
		`{"releases":{"a":` + entry + `}} {"releases":{}}`,
		`{"releases":{"a":` + entry + `}} garbage`,
		`{"releases":{"a":` + strings.Replace(entry, "{", `{"require":["fence"],`, 1) + `}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadManifest(path); err == nil {
			t.Errorf("accepted invalid manifest %s", data)
		}
	}
}

// Task IDs encode a slot in the sorted list. A key lookup must never fall back
// to the previous engine when a release is missing or its key is unset.
func TestManifestRoutesToNamedEngine(t *testing.T) {
	const env = "ROLLOUT_TEST_KEY"
	const token = uint64(1<<60 + 3)
	calls := make(chan uint64, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error("missing engine credentials")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /capabilities":
			_, _ = io.WriteString(w, `{"features":["write_fence"],"state":{"id":"original","tasks":18,"opened":15},"instance":"new"}`)
		case "POST /fence":
			var body struct{ Token uint64 }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			calls <- body.Token
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "manifest.json")
	data := `{"releases":{"b":{"http":"` + server.URL + `/","native":"b:1","keyEnv":"` + env + `"},"a":{"http":"http://a","native":"a:1","keyEnv":"UNUSED"}}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if names := m.Names(); !slices.Equal(names, []string{"a", "b"}) {
		t.Fatal(names)
	}
	t.Setenv(env, "")
	if _, err := m.Engine("b"); err == nil {
		t.Fatal("configured an engine with no key")
	}
	t.Setenv(env, "local-test")
	if _, err := m.Engine("missing"); err == nil {
		t.Fatal("configured an unknown engine")
	}
	e, err := m.Engine("b")
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.Capabilities(t.Context())
	if err != nil || !c.Has("write_fence") || c.Has("unknown") {
		t.Fatalf("capabilities: %+v, %v", c, err)
	}
	target := Target{StateID: "original", StateInstance: "old", StateTasks: 16}
	if !target.Restored(c) {
		t.Fatal("writes after restoring an old copy hid the restore")
	}
	c.State.Opened = 16
	if target.Lost(c) {
		t.Fatal("intact restart marked as lost")
	}
	c.State.ID = "empty"
	if !target.Lost(c) || target.Restored(c) {
		t.Fatal("replacement mistaken for a restored copy")
	}
	if err := e.Fence(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-calls:
		if got != token {
			t.Fatalf("token rounded to %d", got)
		}
	default:
		t.Fatal("no fence sent")
	}
}

func TestUnsupportedEngineRequiresWindow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") != "" {
			http.Error(w, strings.Repeat("x", 1024), http.StatusServiceUnavailable)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	e := Engine{Base: server.URL, Client: server.Client()}
	if _, err := e.Capabilities(t.Context()); !errors.Is(err, ErrNoCapabilities) {
		t.Fatalf("old engine: %v", err)
	}
	err := e.Call(t.Context(), http.MethodGet, "/capabilities", http.Header{"X-Test": {"unavailable"}}, nil, nil)
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusServiceUnavailable || len(status.Body) != 512 {
		t.Fatalf("unexpected upstream error: %v", err)
	}
}
