package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/json"
)

// joinPoster answers the Join GraphQL endpoint with a canned body per company id and records
// the ids it was asked about, so a test can pin both the answer and the request.
type joinPoster struct {
	fakeGetter
	byID  map[int64]string
	asked []int64
}

func (p *joinPoster) PostJSON(_ context.Context, url string, body, v any) error {
	if url != sources.JoinGraphQLURL {
		return errMissing
	}
	input := body.(map[string]any)["variables"].(map[string]any)["input"].(map[string]any)
	id := input["companyId"].(int64)
	p.asked = append(p.asked, id)
	if id == 400 {
		return &sources.StatusError{Method: http.MethodPost, Code: http.StatusBadRequest, URL: url}
	}
	resp, ok := p.byID[id]
	if !ok {
		return errMissing
	}
	return json.Unmarshal([]byte(resp), v)
}

func TestJoinProbe(t *testing.T) {
	poster := &joinPoster{byID: map[int64]string{
		7056:  `{"data":{"publicJobs":{"items":[{"company":{"name":" LichtBlick EaaS GmbH "}}],"pageInfo":{"rowCount":3}}}}`,
		46642: `{"data":{"publicJobs":{"items":[],"pageInfo":{"rowCount":0}}}}`,
		500:   `{"errors":[{"message":"Can not create a field mask."}],"data":{"publicJobs":null}}`,
	}}

	cases := []struct {
		board    string
		wantName string
		wantN    int
		wantErr  bool
	}{
		{"7056", "LichtBlick EaaS GmbH", 3, false},
		{"46642", "", 0, false}, // an empty board (or an unknown id) is a skip
		{"404", "", 0, false},   // unreachable => skip, not failure
		{"500", "", 0, true},    // a GraphQL error surfaces instead of reading as empty
		{"400", "", 0, true},    // so does a query the API rejects outright (HTTP 400)
		{"07056", "", 0, false}, // a non-canonical spelling of a live id is not a second board
		{"acme", "", 0, false},  // a slug is not a board id and is never sent
		{"-3", "", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.board, func(t *testing.T) {
			name, n, err := joinProber{}.probe(context.Background(), poster, tc.board)
			if (err != nil) != tc.wantErr || name != tc.wantName || n != tc.wantN {
				t.Fatalf("probe(%q) = (%q, %d, %v), want (%q, %d, err=%v)", tc.board, name, n, err, tc.wantName, tc.wantN, tc.wantErr)
			}
		})
	}
	if len(poster.asked) != 5 {
		t.Fatalf("asked %v, want only the five canonical numeric ids", poster.asked)
	}
}
