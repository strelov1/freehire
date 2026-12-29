package search

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestSaveJobsPositionChecksTheReceipt(t *testing.T) {
	from := JobsPosition{Instance: "a", Guarded: true}
	held := JobsPosition{Instance: "a", Source: "origin", Seq: 7, Guarded: true}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c JobsCheckpoint
		if r.Method != http.MethodPut || r.URL.Path != jobsPositionPath || r.Header.Get("Authorization") != "Bearer key" ||
			json.NewDecoder(r.Body).Decode(&c) != nil || c != (JobsCheckpoint{From: from, Source: "origin", Seq: 7, Ready: c.Ready}) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := json.NewEncoder(w).Encode(held); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	c := JobsCheckpoint{From: from, Source: "origin", Seq: 7}
	if got, err := SaveJobsPosition(t.Context(), server.URL+"/", "key", c); err != nil || got != held {
		t.Fatalf("saved %+v: %v", got, err)
	}
	// A guard the engine keeps after being told the index is current is no receipt.
	c.Ready = true
	if _, err := SaveJobsPosition(t.Context(), server.URL, "key", c); err == nil || !strings.Contains(err.Error(), "receipt") {
		t.Fatalf("accepted a wrong receipt: %v", err)
	}
}

func TestSearchDBRequestKeepsTheKeyHome(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("followed a redirect with the key")
	}))
	defer elsewhere.Close()
	server := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusTemporaryRedirect))
	defer server.Close()

	_, err := ReadJobsPosition(t.Context(), server.URL, "very-secret")
	if err == nil || !strings.Contains(err.Error(), "307") || strings.Contains(err.Error(), "very-secret") {
		t.Fatalf("unexpected error %v", err)
	}

	t.Setenv("FREEHIRE_SEARCHDB", "1")
	c := NewClient(server.URL, "very-secret")
	if err := c.DeleteJobs(t.Context(), []int64{1}); err == nil {
		t.Error("took a redirect for a removal")
	}
	if err := c.swapIndexes(t.Context(), "jobs", "jobs_rebuild"); err == nil {
		t.Error("took a redirect for a swap")
	}
}
