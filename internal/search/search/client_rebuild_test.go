package search

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestRebuildPushSendsBoundedNDJSON(t *testing.T) {
	oldLimit := maxPushBytes
	maxPushBytes = 1 // One document per request.
	t.Cleanup(func() { maxPushBytes = oldLimit })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.URL.Path != "/indexes/jobs_rebuild/documents" ||
			!strings.HasPrefix(req.Header.Get("Content-Type"), "application/x-ndjson") ||
			req.URL.Query().Get("primaryKey") != "id" {
			t.Errorf("unexpected document request: %s %s (%s)", req.Method, req.URL, req.Header.Get("Content-Type"))
			http.Error(w, "expected an NDJSON document replacement", http.StatusBadRequest)
			return
		}
		var doc JobDocument
		decoder := json.NewDecoder(req.Body)
		if err := decoder.Decode(&doc); err != nil {
			t.Errorf("decode document: %v", err)
			http.Error(w, "invalid document", http.StatusBadRequest)
			return
		}
		if err := decoder.Decode(new(JobDocument)); err != io.EOF {
			t.Errorf("expected one document per request, got %v after the first document", err)
			http.Error(w, "expected one document", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]int64{"taskUid": doc.ID})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-key")
	r := client.NewFacetRebuild()
	r.rebuild = client.manager.Index(r.rebuildUID)
	err := r.Push(t.Context(), []JobDocument{{ID: 11}, {ID: 22}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.tasks) != 2 || r.tasks[0] != 11 || r.tasks[1] != 22 {
		t.Fatalf("tracked tasks %v, want [11 22]", r.tasks)
	}
}

// SearchDB has already failed the batch when it answers, so the scan can stop there.
func TestRebuildPushReportsAFailedBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"taskUid":3,"indexUid":"jobs_rebuild","status":"failed"}`)
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "test-key")
	r := client.NewFacetRebuild()
	r.rebuild = client.manager.Index(r.rebuildUID)
	if err := r.Push(t.Context(), []JobDocument{{ID: 11}}); err == nil || !strings.Contains(err.Error(), "task 3 failed") {
		t.Fatalf("pushed: %v", err)
	}
}

func TestRebuildSizes(t *testing.T) {
	for _, tt := range []struct {
		name, body     string
		status         int
		live, leftover uint64
		wantErr        bool
	}{
		{"the used size, not the file size", `{"indexes":{"jobs":{"indexSize":256920719360,"usedIndexSize":170071834624},"companies":{"indexSize":9,"usedIndexSize":8}}}`, http.StatusOK, 170071834624, 0, false},
		{"the whole file an aborted run left", `{"indexes":{"jobs":{"indexSize":20,"usedIndexSize":10},"jobs_rebuild":{"indexSize":7,"usedIndexSize":5}}}`, http.StatusOK, 10, 7, false},
		{"no index yet", `{"indexes":{}}`, http.StatusOK, 0, 0, false},
		{"engine error", `{"message":"boom","code":"internal","type":"internal","link":""}`, http.StatusInternalServerError, 0, 0, true},
		{"an engine that does not report it", `{"indexes":{"jobs":{"numberOfDocuments":3}}}`, http.StatusOK, 0, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/stats" {
					t.Errorf("read %s, want /stats", req.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()

			live, leftover, err := NewClient(srv.URL, "test-key").RebuildSizes(t.Context())

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want an error: %t", err, tt.wantErr)
			}
			if live != tt.live || leftover != tt.leftover {
				t.Errorf("sizes = %d and %d, want %d and %d", live, leftover, tt.live, tt.leftover)
			}
		})
	}
}
