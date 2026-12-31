package search

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRolloutGenerationTracksGateway(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", "")
	t.Setenv("FREEHIRE_SEARCHDB_KEY", "reader")
	t.Setenv("MEILI_MASTER_KEY", "worker")
	check := func(generation string, available bool) {
		t.Helper()
		if got, ok := RolloutGeneration(t.Context()); got != generation || ok != available {
			t.Fatalf("RolloutGeneration = %q, %v, want %q, %v", got, ok, generation, available)
		}
	}
	check("", true)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rollout":
			switch r.Header.Get("Authorization") {
			case "Bearer reader":
				_, _ = w.Write([]byte(`{"generation":"a-1"}`))
			case "Bearer worker":
				_, _ = w.Write([]byte(`{"generation":"b-2"}`))
			default:
				w.WriteHeader(http.StatusUnauthorized)
			}
		case "/redirect":
			http.Redirect(w, r, "/rollout", http.StatusTemporaryRedirect)
		case "/unavailable":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"generation":"stale"}`))
		case "/empty":
			_, _ = w.Write([]byte(`{"generation":""}`))
		default:
			_, _ = w.Write([]byte("{"))
		}
	}))
	defer gateway.Close()
	t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", gateway.URL+"/rollout")
	check("a-1", true)
	for _, path := range []string{"/redirect", "/unavailable", "/empty", "/invalid"} {
		t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", gateway.URL+path)
		check("", false)
	}
	t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", "://")
	check("", false)
	t.Setenv("FREEHIRE_SEARCHDB_KEY", "")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", gateway.URL+"/rollout")
	check("b-2", true)
}

func TestRolloutTransportPinsOnlyMaintenanceReads(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "")
	ctx := t.Context()
	if pinned(pinWriter(ctx)) {
		t.Fatal("ordinary search must still be eligible for the native protocol")
	}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{readHeader, releaseHeader, "X-Test-Epoch"} {
			w.Header().Set(name, r.Header.Get(name))
		}
	}))
	defer peer.Close()
	client := &http.Client{Transport: rolloutTransport{base: http.DefaultTransport}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, peer.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(req *http.Request, release, read, epoch string) {
		t.Helper()
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.Header.Get(releaseHeader) != release || resp.Header.Get(readHeader) != read || resp.Header.Get("X-Test-Epoch") != epoch {
			t.Fatalf("gateway received wrong headers: %v", resp.Header)
		}
		if len(req.Header) != 0 {
			t.Fatalf("transport changed caller's headers: %v", req.Header)
		}
	}
	check(req, "", "", "")
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "blue")
	base := WithRolloutHeader(ctx, "X-Test-Epoch", "7")
	writer := pinWriter(base)
	if !pinned(writer) {
		t.Fatal("pinned reads must go through HTTP")
	}
	check(req.WithContext(writer), "blue", "writer", "7")
	check(req.WithContext(base), "blue", "", "7")
	check(req, "blue", "", "")
}
