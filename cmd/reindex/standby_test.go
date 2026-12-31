package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/search/search"
)

func TestPublishStandbyAfterLostReply(t *testing.T) {
	previous := publishPause
	publishPause = 0
	t.Cleanup(func() { publishPause = previous })

	saved := search.JobsPosition{Instance: "candidate", Source: "origin", Seq: 7, Guarded: true}
	for _, tc := range []struct {
		name string
		live search.JobsPosition
		ok   bool
	}{
		{"follower advanced", search.JobsPosition{Instance: "candidate", Source: "origin", Seq: 8}, true},
		{"different index", search.JobsPosition{Instance: "other", Source: "origin", Seq: 8}, false},
		{"different source", search.JobsPosition{Instance: "candidate", Source: "other", Seq: 8}, false},
		{"regressed", search.JobsPosition{Instance: "candidate", Source: "origin", Seq: 6}, false},
		{"guarded", search.JobsPosition{Instance: "candidate", Source: "origin", Seq: 8, Guarded: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST /indexes/jobs_rebuild/publish", func(http.ResponseWriter, *http.Request) {
				// Publication consumed jobs_rebuild. The follower saved a new
				// checkpoint before the client could recover the reply.
				panic(http.ErrAbortHandler)
			})
			mux.HandleFunc("GET /indexes/jobs/drain-position", func(w http.ResponseWriter, _ *http.Request) {
				if err := json.NewEncoder(w).Encode(tc.live); err != nil {
					t.Error(err)
				}
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			if err := publishStandby(t.Context(), server.URL, "key", saved); (err == nil) != tc.ok {
				t.Fatalf("live position %+v, publish error %v", tc.live, err)
			}
		})
	}
}
