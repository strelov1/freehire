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

// The two SearchDB indexes that hold a drain position: the one that serves
// search and the one a full rebuild fills beside it.
const (
	LiveJobs    = facetIndexUID
	RebuiltJobs = facetRebuildUID
)

// ErrNoIndex reports that the engine answered 404.
var ErrNoIndex = errors.New("search: no such index")

func jobsIndexPath(uid, route string) string { return "/indexes/" + uid + "/" + route }

// JobsPosition is how far the SearchDB jobs index got through PostgreSQL's
// acknowledgement log: everything acknowledged up to Seq is in the index.
// After and Offset are the two cursors of the drain's catalogue audit, and
// Guarded reports that the engine refuses reads until it is told it is current.
type JobsPosition struct {
	Instance string `json:"instance"` // changes on every restart and index swap or publish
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

// ReadJobsPosition asks the engine where a jobs index stands.
func ReadJobsPosition(ctx context.Context, endpoint, key, uid string) (JobsPosition, error) {
	var p JobsPosition
	err := SearchDBRequest(ctx, endpoint, key, http.MethodGet, jobsIndexPath(uid, "drain-position"), nil, &p)
	return p, err
}

// SaveJobsPosition stores c and returns the position the engine holds now.
func SaveJobsPosition(ctx context.Context, endpoint, key, uid string, c JobsCheckpoint) (JobsPosition, error) {
	var saved JobsPosition
	if err := SearchDBRequest(ctx, endpoint, key, http.MethodPut, jobsIndexPath(uid, "drain-position"), c, &saved); err != nil {
		return JobsPosition{}, err
	}
	want := JobsPosition{Instance: c.From.Instance, Source: c.Source, Seq: c.Seq, After: c.After, Offset: c.Offset,
		Guarded: c.From.Guarded && !c.Ready}
	if saved != want {
		return JobsPosition{}, errors.New("wrong SearchDB recovery receipt")
	}
	return saved, nil
}

// PublishRebuiltJobs puts the rebuilt index, standing at from, in place of the
// live one, whatever state that is in. The engine refuses when a position was
// saved in the live index after from. So after an error, when it may still be at
// work on this or may yet receive it, saving one there keeps the live index.
func PublishRebuiltJobs(ctx context.Context, endpoint, key string, from JobsPosition) (JobsPosition, error) {
	var live JobsPosition
	// The engine takes a snapshot first, which is minutes on a large index.
	if err := searchDBCall(ctx, 30*time.Minute, endpoint, key, http.MethodPost, jobsIndexPath(RebuiltJobs, "publish"),
		struct {
			From JobsPosition `json:"from"`
		}{from}, &live); err != nil {
		// Only the reply may be lost, to this request or to one before it.
		now, readErr := ReadJobsPosition(ctx, endpoint, key, LiveJobs)
		if readErr != nil || now.Instance != from.Instance {
			return JobsPosition{}, err
		}
		live = now
	}
	want := from
	want.Guarded = false
	if live != want {
		return JobsPosition{}, errors.New("wrong SearchDB publish receipt")
	}
	return live, nil
}

// SearchDBRequest calls one of the drain routes only SearchDB has. It never
// follows a redirect with the key, and its errors carry neither the key nor the
// engine's reply.
func SearchDBRequest(ctx context.Context, endpoint, key, method, path string, body, out any) error {
	return searchDBCall(ctx, 60*time.Second, endpoint, key, method, path, body, out)
}

func searchDBCall(ctx context.Context, timeout time.Duration, endpoint, key, method, path string, body, out any) error {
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
	ApplyRolloutHeaders(req)
	client := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("SearchDB %s %s returned %d", method, path, resp.StatusCode)
		if resp.StatusCode == http.StatusNotFound {
			err = fmt.Errorf("%w: %w", ErrNoIndex, err)
		}
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
