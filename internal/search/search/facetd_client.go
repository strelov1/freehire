package search

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"
)

// FacetdClient is a FacetEngine that talks to the facetd service over HTTP.
//
// Wire format (JSON, the server implements exactly this):
//
//	POST {base}/facets   {"filter": F, "facets": ["skills", ...]}
//	  200 {"total": 123, "distribution": {"skills": {"go": 10}},
//	       "stats": {"enrichment.salary_min": {"min": 1, "max": 2}}}
//	POST {base}/distinct {"filter": F, "attr": "company_slug"}
//	  200 {"count": 42}
//
// F is null, a string, an array of strings, or an array of arrays of strings (the
// Meilisearch filter shapes). 422 {"error": "..."} means an unsupported filter or
// attribute (ErrEngineUnsupported); 503 means not ready (ErrEngineNotReady); 400 to a
// /write is ErrFacetdRejected; anything else is a plain error. The deadline is the ctx's.
type FacetdClient struct {
	base          string
	hc            *http.Client
	confirmWrites bool
}

// newConfirmedFacetdWriter requires a ready legacy index and a generation
// receipt on each pilot wave. Never redirect documents to a second host.
func newConfirmedFacetdWriter(baseURL string) *FacetdClient {
	c := NewFacetdClient(baseURL, &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
	c.confirmWrites = true
	return c
}

// NewFacetdClient returns a client for the facetd service at baseURL.
func NewFacetdClient(baseURL string, hc *http.Client) *FacetdClient {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &FacetdClient{base: strings.TrimRight(baseURL, "/"), hc: hc}
}

type facetdFilter struct {
	Filter any `json:"filter"`
}

type facetdFacetsReq struct {
	facetdFilter
	Facets []string `json:"facets"`
}

type facetdDistinctReq struct {
	facetdFilter
	Attr string `json:"attr"`
}

type facetdFacetsResp struct {
	Total        int64                       `json:"total"`
	Distribution map[string]map[string]int64 `json:"distribution"`
	Stats        map[string]FacetStat        `json:"stats"`
}

func (c *FacetdClient) Facets(ctx context.Context, filter any, facets []string) (FacetEngineAnswer, error) {
	var r facetdFacetsResp
	if err := c.post(ctx, "/facets", facetdFacetsReq{facetdFilter{filter}, facets}, &r); err != nil {
		return FacetEngineAnswer{}, err
	}
	return FacetEngineAnswer(r), nil
}

func (c *FacetdClient) DistinctCount(ctx context.Context, filter any, attr string) (int64, error) {
	var r struct {
		Count int64 `json:"count"`
	}
	if err := c.post(ctx, "/distinct", facetdDistinctReq{facetdFilter{filter}, attr}, &r); err != nil {
		return 0, err
	}
	return r.Count, nil
}

func (c *FacetdClient) post(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("facetd %s: %w", path, err) // keeps context.DeadlineExceeded matchable
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
		if out == nil { // the status is the whole answer: a body cut on the way changes nothing
			return nil
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("facetd %s: decode: %w", path, err)
		}
		return nil
	case http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %s", ErrEngineUnsupported, facetdErrBody(resp.Body))
	case http.StatusServiceUnavailable:
		return fmt.Errorf("%w: %s", ErrEngineNotReady, facetdErrBody(resp.Body))
	case http.StatusBadRequest:
		return fmt.Errorf("%w: facetd %s: %s", ErrFacetdRejected, path, facetdErrBody(resp.Body))
	}
	return fmt.Errorf("facetd %s: status %d: %s", path, resp.StatusCode, facetdErrBody(resp.Body))
}

func facetdErrBody(r io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(r, 512))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return e.Error
	}
	return strings.TrimSpace(string(b))
}

// FacetdWrite is one /write batch: documents to upsert, ids to close, mark duplicate or
// delete, and values to assign by filter.
type FacetdWrite struct {
	Upserts   []JobDocument
	Close     []int64
	Duplicate []int64
	Delete    []int64
	// Assign names no job, so IDs cannot list its changes and facetd_outbox cannot hold them: a
	// caller whose write failed has to send it again.
	Assign []FacetdAssign
}

// FacetdAssign sets the string attribute Attr to Value on every document Filter (one fragment)
// matches, facetd's counterpart of Meilisearch's edit by function.
type FacetdAssign struct {
	Filter string `json:"filter"`
	Attr   string `json:"attr"`
	Value  string `json:"value"`
}

// Empty reports whether the batch carries nothing to send.
func (w FacetdWrite) Empty() bool {
	return len(w.Upserts)+len(w.Close)+len(w.Duplicate)+len(w.Delete)+len(w.Assign) == 0
}

// Write applies one batch to facetd (POST /write). Documents go without `_vectors`: facetd
// indexes none and the chunks are most of a document's bytes. A not-ready facetd answers
// ErrEngineNotReady.
func (c *FacetdClient) Write(ctx context.Context, w FacetdWrite) error {
	body := struct {
		Upserts   []JobDocument  `json:"upserts"`
		Close     []int64        `json:"close"`
		Duplicate []int64        `json:"duplicate"`
		Delete    []int64        `json:"delete"`
		Assign    []FacetdAssign `json:"assign,omitempty"`
	}{withoutVectors(w.Upserts), w.Close, w.Duplicate, w.Delete, w.Assign}
	if c.confirmWrites {
		var receipt struct{ Generation uint64 }
		if err := c.post(ctx, "/write", body, &receipt); err != nil {
			return err
		}
		if receipt.Generation == 0 {
			return fmt.Errorf("facetd /write: missing live generation")
		}
		return nil
	}
	return c.post(ctx, "/write", body, &struct{}{})
}

// withoutVectors copies docs without their `_vectors`, leaving the caller's intact.
func withoutVectors(docs []JobDocument) []JobDocument {
	slim := make([]JobDocument, len(docs))
	for i, d := range docs {
		d.Vectors = DocumentVectors{}
		slim[i] = d
	}
	return slim
}

// RebuildStep posts one bodyless step of facetd's rebuild: begin, commit or abort. facetd
// builds the new generation off to the side and swaps it in on commit.
func (c *FacetdClient) RebuildStep(ctx context.Context, step string) error {
	return c.post(ctx, "/rebuild/"+step, nil, nil)
}

// RebuildPush adds documents to the open rebuild, without their vectors.
func (c *FacetdClient) RebuildPush(ctx context.Context, docs []JobDocument) error {
	return c.post(ctx, "/rebuild/push", map[string]any{"docs": withoutVectors(docs)}, nil)
}

// Ready returns nil when facetd answers GET /ready with 200, ErrEngineNotReady on 503.
func (c *FacetdClient) Ready(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/ready", nil)
	if err != nil {
		return err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("facetd /ready: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
		if c.confirmWrites {
			var receipt struct{ Ready bool }
			if err := json.NewDecoder(resp.Body).Decode(&receipt); err != nil || !receipt.Ready {
				return ErrEngineNotReady
			}
		}
		return nil
	case http.StatusServiceUnavailable:
		return fmt.Errorf("%w: %s", ErrEngineNotReady, facetdErrBody(resp.Body))
	}
	return fmt.Errorf("facetd /ready: status %d", resp.StatusCode)
}

// IDs lists the job id of every change in the batch but Assign's.
func (w FacetdWrite) IDs() []int64 {
	ids := make([]int64, 0, len(w.Upserts)+len(w.Close)+len(w.Duplicate)+len(w.Delete))
	for _, d := range w.Upserts {
		ids = append(ids, d.ID)
	}
	ids = append(ids, w.Close...)
	ids = append(ids, w.Duplicate...)
	return append(ids, w.Delete...)
}
