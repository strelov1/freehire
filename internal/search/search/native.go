package search

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/meilisearch/meilisearch-go"
	"github.com/strelov1/freehire/internal/platform/json"
)

// The FreeHire SearchDB service shares a catalogue between this read protocol
// and the HTTP maintenance routes. Each connection processes one call at a time.
// The key travels in plaintext. Use only loopback or an encrypted private link.
const (
	nativeHello byte = iota
	nativeJobs
	nativeCompanies
	nativeMulti
	nativeGrouped
	nativeSuggestions
)

const (
	nativeMaxFrame       = 64 << 20
	nativeMaxConnections = 16
)

type nativeClient struct {
	addr, key string
	slots     chan struct{}
	idle      chan net.Conn
}

func newNativeClient(key string) *nativeClient {
	addr := os.Getenv("FREEHIRE_NATIVE_ADDR")
	if !SearchDBEnabled() || addr == "" {
		return nil
	}
	return &nativeClient{
		addr:  addr,
		key:   key,
		slots: make(chan struct{}, nativeMaxConnections),
		idle:  make(chan net.Conn, nativeMaxConnections),
	}
}

// Frames have a little-endian length including one operation or status byte.
// Bound the reply before allocating. The hello contains the key, never a document.
func exchange(conn net.Conn, op byte, body []byte) (byte, []byte, error) {
	size := len(body)
	if size >= nativeMaxFrame {
		return 0, nil, fmt.Errorf("%w: searchdb request too large", ErrBadQuery)
	}
	var header [5]byte
	binary.LittleEndian.PutUint32(header[:4], uint32(size)+1)
	header[4] = op
	bufs := net.Buffers{header[:], body}
	if _, err := bufs.WriteTo(conn); err != nil {
		return 0, nil, err
	}
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return 0, nil, err
	}
	n := binary.LittleEndian.Uint32(header[:4])
	if n < 1 || n > nativeMaxFrame || header[4] > 3 || (op == nativeHello && n > 4096) {
		return 0, nil, errors.New("searchdb: invalid reply header")
	}
	reply := make([]byte, n-1)
	_, err := io.ReadFull(conn, reply)
	return header[4], reply, err
}

// Request cancellation closes only this borrower's socket. Never publish it
// back to the pool if cancellation has already started.
func (n *nativeClient) send(ctx context.Context, conn net.Conn, op byte, body []byte) (byte, []byte, error) {
	fresh := conn == nil
	if fresh {
		var err error
		conn, err = (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", n.addr)
		if err != nil {
			return 0, nil, err
		}
	}
	reuse := false
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer func() {
		if stop() && reuse {
			n.idle <- conn
		} else {
			_ = conn.Close()
		}
	}()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return 0, nil, err
	}
	if fresh {
		code, ack, err := exchange(conn, nativeHello, []byte(n.key))
		if err != nil {
			return 0, nil, err
		}
		if code != 0 || len(ack) != 0 {
			return 0, nil, errors.New("searchdb: handshake refused")
		}
	}
	code, reply, err := exchange(conn, op, body)
	reuse = err == nil
	return code, reply, err
}

func (n *nativeClient) request(ctx context.Context, op byte, body []byte) (byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	select {
	case n.slots <- struct{}{}:
		defer func() { <-n.slots }()
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
	select {
	case conn := <-n.idle:
		code, data, err := n.send(ctx, conn, op, body)
		// The server may have retired an idle socket. Retry a read once
		// on a new connection, never a refusal or a mutation.
		if err == nil || ctx.Err() != nil {
			return code, data, err
		}
		var transportErr net.Error
		if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) &&
			(!errors.As(err, &transportErr) || transportErr.Timeout()) {
			return 0, nil, err
		}
	default:
	}
	return n.send(ctx, nil, op, body)
}

func (n *nativeClient) call(ctx context.Context, op byte, request, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(n.key) == 0 || len(n.key) > 4095 {
		return errors.New("searchdb: invalid key length")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("searchdb: encode query: %w", err)
	}
	if len(body) >= nativeMaxFrame {
		return fmt.Errorf("%w: searchdb request too large", ErrBadQuery)
	}
	code, reply, err := n.request(ctx, op, body)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return (&meilisearch.Error{}).WithErrCode(meilisearch.CommunicationError, err)
	}
	if code != 0 {
		// Keep queryErr, IsUnavailable and missing-dictionary handling identical
		// on both transports. Never attach the key or request to the error.
		status := [...]int{0, http.StatusBadRequest, http.StatusServiceUnavailable, http.StatusNotFound}
		e := &meilisearch.Error{StatusCode: status[code], StatusCodeExpected: []int{http.StatusOK}}
		e.ErrorBody(reply)
		return e.WithErrCode(meilisearch.APIError)
	}
	if err := json.Unmarshal(reply, result); err != nil {
		return fmt.Errorf("searchdb: decode reply: %w", err)
	}
	return nil
}

// Decode hot-path hits straight into their destination. The SDK's Hits format
// otherwise splits each document by field and re-encodes it for DecodeInto.
func nativeHits[T any](ctx context.Context, n *nativeClient, op byte, req any) ([]T, int64, error) {
	var result struct {
		Hits  []T   `json:"hits"`
		Total int64 `json:"estimatedTotalHits"`
	}
	err := n.call(ctx, op, req, &result)
	return result.Hits, result.Total, err
}

func (n *nativeClient) jobHits(ctx context.Context, op byte, req any) (SearchResult, error) {
	hits, total, err := nativeHits[JobDocument](ctx, n, op, req)
	if err != nil {
		return SearchResult{}, queryErr(ctx, "search: query", err)
	}
	return SearchResult{Hits: hits, Total: total}, nil
}

// Keep the SDK's response shape for counts and sitemap projections.
func (c *Client) searchIndex(ctx context.Context, q string, req *meilisearch.SearchRequest) (*meilisearch.SearchResponse, error) {
	if c.native == nil || pinned(ctx) {
		return c.facet.Search(ctx, q, req)
	}
	req.Query = q
	if req.Limit == 0 && req.HitsPerPage == nil {
		req.HitsPerPage = new(int64)
	}
	var resp meilisearch.SearchResponse
	err := c.native.call(ctx, nativeJobs, req, &resp)
	return &resp, err
}

func (c *Client) searchFederation(ctx context.Context, req *meilisearch.MultiSearchRequest) (*meilisearch.MultiSearchResponse, error) {
	if c.native == nil || pinned(ctx) {
		return c.manager.MultiSearch(ctx, req)
	}
	var resp meilisearch.MultiSearchResponse
	err := c.native.call(ctx, nativeMulti, req, &resp)
	return &resp, err
}

func (c *Client) groupedFacets(ctx context.Context, query string, reqs []FacetReq, totalFilter any) (FacetResult, error) {
	alts, err := parseJobQuery(query, false)
	if err != nil {
		return FacetResult{}, err
	}
	for i := range alts {
		alts[i].Text = wholeWords(alts[i].Text)
	}
	reduced := make([]FacetReq, len(reqs))
	for i, r := range reqs {
		reduced[i] = FacetReq{Attr: r.Attr, Filter: withOpenJobs(r.Filter)}
	}
	req := struct {
		Queries []Alternative `json:"queries"`
		Filter  any           `json:"filter"`
		Facets  []FacetReq    `json:"facets"`
	}{alts, withOpenJobs(totalFilter), reduced}
	var reply struct {
		Total        int64                       `json:"totalHits"`
		Distribution map[string]map[string]int64 `json:"facetDistribution"`
		Stats        map[string]FacetStat        `json:"facetStats"`
	}
	if err := c.native.call(ctx, nativeGrouped, req, &reply); err != nil {
		return FacetResult{}, queryErr(ctx, "search: grouped facets", err)
	}
	res := buildFacetResult(rawFacets(reply))
	for _, r := range reqs {
		if r.Attr == "regions" {
			if err := widenImpliedRegionCounts(ctx, query, r.Filter, res.Facets[r.Attr], c.facetSearch); err != nil {
				return FacetResult{}, err
			}
			break
		}
	}
	return res, nil
}
