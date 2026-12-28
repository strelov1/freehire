package search

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/meilisearch/meilisearch-go"
)

type searchDBTaskTransport func(*http.Request) (*http.Response, error)

func (f searchDBTaskTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSearchDBLiveWrites(t *testing.T) {
	ids := []int64{1}
	writes := []struct {
		name string
		path string
		run  func(*Async, context.Context) error
	}{
		{"index", "/documents", func(a *Async, ctx context.Context) error {
			return a.IndexJobs(ctx, []JobDocument{{ID: 1}})
		}},
		{"close", "/documents/edit", func(a *Async, ctx context.Context) error {
			return a.CloseJobs(ctx, ids)
		}},
		{"duplicate", "/documents/edit", func(a *Async, ctx context.Context) error {
			return a.MarkDuplicateJobs(ctx, ids)
		}},
		{"delete", "/documents/delete-batch", func(a *Async, ctx context.Context) error {
			return a.DeleteJobs(ctx, ids)
		}},
	}
	statuses := []struct {
		name, flag, submitted, settled string
		wantPolls                      int
	}{
		{"committed", "1", `,"status":"succeeded"`, "succeeded", 0},
		{"disabled", "", `,"status":"succeeded"`, "succeeded", 1},
		{"enqueued", "1", `,"status":"enqueued"`, "succeeded", 2},
		{"missing", "1", "", "succeeded", 1},
		{"failed", "1", `,"status":"failed"`, "failed", 1},
		{"failed after enqueue", "1", `,"status":"enqueued"`, "failed", 1},
	}
	for _, write := range writes {
		for _, status := range statuses {
			t.Run(write.name+"/"+status.name, func(t *testing.T) {
				t.Setenv("FREEHIRE_SEARCHDB", status.flag)
				var submissions, polls int
				transport := searchDBTaskTransport(func(req *http.Request) (*http.Response, error) {
					var code int
					var body string
					switch {
					case req.Method == http.MethodPost && req.URL.Path == "/indexes/jobs"+write.path:
						submissions++
						code = http.StatusAccepted
						body = `{"taskUid":7` + status.submitted + `}`
					case req.Method == http.MethodGet && req.URL.Path == "/tasks/7":
						polls++
						code = http.StatusOK
						taskStatus := status.settled
						if status.wantPolls == 2 && polls == 1 {
							taskStatus = "processing"
						}
						body = fmt.Sprintf(`{"uid":7,"status":%q,"error":{"message":"write rejected"}}`, taskStatus)
					default:
						return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					}
					return &http.Response{
						StatusCode: code,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(strings.NewReader(body)),
					}, nil
				})
				engine := meilisearch.New("http://search.test",
					meilisearch.WithCustomClient(&http.Client{Transport: transport}), meilisearch.DisableRetries())
				a := (&Client{facet: engine.Index(facetIndexUID)}).Async()
				if err := write.run(a, t.Context()); err != nil {
					t.Fatalf("submit: %v", err)
				}
				err := a.Wait(t.Context())
				if status.settled == "failed" {
					if err == nil || err.Error() != "search: task 7 failed: write rejected" {
						t.Fatalf("wait: got %v, want task failure", err)
					}
				} else if err != nil {
					t.Fatalf("wait: %v", err)
				}
				if submissions != 1 || polls != status.wantPolls {
					t.Fatalf("got %d submissions and %d polls, want 1 and %d", submissions, polls, status.wantPolls)
				}
			})
		}
	}
}
