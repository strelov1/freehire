package search

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

const jobsPositionPath = "/indexes/jobs/drain-position"

// JobsPosition is how far the SearchDB jobs index got through PostgreSQL's
// acknowledgement log: everything acknowledged up to Seq is in the index.
// After and Offset are the two cursors of the drain's catalogue audit, and
// Guarded reports that the engine refuses reads until it is told it is current.
type JobsPosition struct {
	Instance string `json:"instance"` // changes on every restart and index swap
	Source   string `json:"source"`   // empty until the index is loaded
	Seq      int64  `json:"seq"`
	After    int64  `json:"after"`
	Offset   int64  `json:"offset"`
	Guarded  bool   `json:"guarded"`
}

// JobsCheckpoint replaces the position From, which the engine refuses once it
// no longer holds it. Ready also opens reads.
type JobsCheckpoint struct {
	From   JobsPosition `json:"from"`
	Source string       `json:"source"`
	Seq    int64        `json:"seq"`
	After  int64        `json:"after"`
	Offset int64        `json:"offset"`
	Ready  bool         `json:"ready"`
}

// ReadJobsPosition asks the engine where its jobs index stands.
func ReadJobsPosition(ctx context.Context, endpoint, key string) (JobsPosition, error) {
	var p JobsPosition
	err := SearchDBRequest(ctx, endpoint, key, http.MethodGet, jobsPositionPath, nil, &p)
	return p, err
}

// SaveJobsPosition stores c and returns the position the engine holds now.
func SaveJobsPosition(ctx context.Context, endpoint, key string, c JobsCheckpoint) (JobsPosition, error) {
	var saved JobsPosition
	if err := SearchDBRequest(ctx, endpoint, key, http.MethodPut, jobsPositionPath, c, &saved); err != nil {
		return JobsPosition{}, err
	}
	want := JobsPosition{Instance: c.From.Instance, Source: c.Source, Seq: c.Seq, After: c.After, Offset: c.Offset,
		Guarded: c.From.Guarded && !c.Ready}
	if saved != want {
		return JobsPosition{}, errors.New("wrong SearchDB recovery receipt")
	}
	return saved, nil
}

// SearchDBRequest calls one of the drain routes only SearchDB has. It never
// follows a redirect with the key, and its errors carry neither the key nor the
// engine's reply.
func SearchDBRequest(ctx context.Context, endpoint, key, method, path string, body, out any) error {
	var data io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		data = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(endpoint, "/")+path, data)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SearchDB %s %s returned %d", method, path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
