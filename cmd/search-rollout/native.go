package main

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// The engine's binary protocol: a little-endian length, one byte of operation or
// status, then JSON. Requests start with operation 0 carrying the key.
const (
	maxFrame     = 64 << 20
	nativeHello  = 0
	nativeSearch = 1
	nativeCompan = 2
	nativeMulti  = 3
	nativeGroup  = 4
	nativeSugges = 5
)

func readFrame(r io.Reader, limit int) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.LittleEndian.Uint32(header[:4]))
	if n < 1 || n > limit {
		return 0, nil, errors.New("invalid frame size")
	}
	body := make([]byte, n-1)
	_, err := io.ReadFull(r, body)
	return header[4], body, err
}

func writeFrame(w io.Writer, code byte, body []byte) error {
	frame := make([]byte, 5, 5+len(body))
	binary.LittleEndian.PutUint32(frame, uint32(len(body)+1)) //nolint:gosec // frames are bounded far below 4 GiB
	frame[4] = code
	_, err := w.Write(append(frame, body...))
	return err
}

// nativePool keeps authenticated connections to one release.
type nativePool struct {
	addr, key string
	idle      chan net.Conn
}

func (p *nativePool) dial(ctx context.Context) (net.Conn, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", p.addr)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	if err := writeFrame(conn, nativeHello, []byte(p.key)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if code, _, err := readFrame(conn, maxFrame); err != nil || code != 0 {
		_ = conn.Close()
		return nil, errors.New("engine refused the native handshake")
	}
	return conn, nil
}

func (p *nativePool) roundTrip(ctx context.Context, op byte, body []byte) (reply, error) {
	select {
	case conn := <-p.idle:
		// An idle connection may have been closed by the engine meanwhile.
		if r, err := p.exchange(ctx, conn, op, body); err == nil || ctx.Err() != nil {
			return r, err
		}
	default:
	}
	conn, err := p.dial(ctx)
	if err != nil {
		return reply{}, err
	}
	return p.exchange(ctx, conn, op, body)
}

// exchange sends one request and returns the connection to the pool.
func (p *nativePool) exchange(ctx context.Context, conn net.Conn, op byte, body []byte) (reply, error) {
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	err := writeFrame(conn, op, body)
	var code byte
	var data []byte
	if err == nil {
		code, data, err = readFrame(conn, maxFrame)
	}
	if err != nil {
		_ = conn.Close()
		return reply{}, err
	}
	select {
	case p.idle <- conn:
	default:
		_ = conn.Close()
	}
	status := map[byte]int{0: http.StatusOK, 1: http.StatusBadRequest, 2: http.StatusServiceUnavailable, 3: http.StatusNotFound}[code]
	if status == 0 {
		status = http.StatusBadGateway
	}
	return reply{status: status, body: data}, nil
}

func nativeCode(status int) byte {
	switch status {
	case http.StatusOK:
		return 0
	case http.StatusNotFound:
		return 3
	case http.StatusServiceUnavailable:
		return 2
	}
	return 1
}

// nativeRoute names the collections a binary read covers, with the path the
// cohort and exclusion rules use.
func nativeRoute(op byte, body []byte) (string, []string) {
	switch op {
	case nativeSearch:
		return "/indexes/jobs/search", []string{"jobs"}
	case nativeCompan:
		return "/indexes/companies/search", []string{"companies"}
	case nativeMulti:
		return "/multi-search", readIndexes(http.MethodPost, "/multi-search", body)
	case nativeGroup:
		return "/grouped", []string{"jobs"}
	case nativeSugges:
		return "/indexes/suggestions/search", []string{"suggestions"}
	}
	return "", nil
}

func (g *gateway) serveNative(ctx context.Context, listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil //nolint:nilerr // the listener closed because the gateway stops
			}
			return err
		}
		go g.nativeSession(ctx, conn)
	}
}

func (g *gateway) nativeSession(ctx context.Context, conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	op, key, err := readFrame(conn, 4096)
	if err != nil {
		return
	}
	if op != nativeHello || subtle.ConstantTimeCompare(key, g.key) != 1 {
		_ = writeFrame(conn, 1, []byte("{}"))
		return
	}
	if err := writeFrame(conn, 0, nil); err != nil {
		return
	}
	for {
		_ = conn.SetDeadline(time.Now().Add(5 * time.Minute))
		op, body, err := readFrame(conn, maxFrame)
		if err != nil {
			return
		}
		result := g.nativeRead(ctx, op, body)
		_ = conn.SetDeadline(time.Now().Add(readTimeout))
		if err := writeFrame(conn, nativeCode(result.status), result.body); err != nil {
			return
		}
	}
}

func (g *gateway) nativeRead(ctx context.Context, op byte, body []byte) reply {
	failure := func(status int, message string) reply {
		data, _ := json.Marshal(map[string]string{"code": "internal", "message": message})
		return reply{status: status, body: data}
	}
	path, indexes := nativeRoute(op, body)
	if path == "" || indexes == nil {
		return failure(http.StatusBadRequest, "unsupported operation")
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	var result reply
	if err := g.unhidden(slices.Contains(indexes, "jobs"), func() (err error) {
		_, result, err = g.answer(ctx, path, body, indexes, func(ctx context.Context, release string, body []byte) (reply, error) {
			return g.natives[release].roundTrip(ctx, op, body)
		})
		return err
	}); err != nil {
		return failure(http.StatusServiceUnavailable, "SearchDB unavailable")
	}
	return result
}
