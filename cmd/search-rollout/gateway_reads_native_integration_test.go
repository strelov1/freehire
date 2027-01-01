//go:build integration

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func readCIListen(t *testing.T) net.Listener {
	t.Helper()
	var cfg net.ListenConfig
	l, err := cfg.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

type readCINativePeer struct {
	name   string
	status atomic.Uint32
	calls  atomic.Int32
	deny   atomic.Bool
}

// Closing after each reply forces the gateway to recover stale pooled sockets.
// Echo the request so tests can check exclusions on the wire.
func (p *readCINativePeer) readCIExchange(c net.Conn) error {
	defer func() { _ = c.Close() }()
	if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	op, key, err := readFrame(c, 4096)
	if err != nil {
		return err
	}
	if op != 0 || string(key) != "engine-"+p.name {
		return fmt.Errorf("%s: wrong native handshake", p.name)
	}
	if p.deny.Load() {
		return writeFrame(c, 1, nil)
	}
	if err := writeFrame(c, 0, nil); err != nil {
		return err
	}
	op, data, err := readFrame(c, maxFrame)
	if err != nil {
		return err
	}
	p.calls.Add(1)
	body := fmt.Sprintf(`{"release":%q,"op":%d,"request":%s}`, p.name, op, data)
	status := p.status.Load()
	if status > 255 {
		return fmt.Errorf("invalid test status %d", status)
	}
	return writeFrame(c, byte(status), []byte(body))
}

func readCIPeerTCP(t *testing.T, x *readCIRig, name string) *readCINativePeer {
	t.Helper()
	l := readCIListen(t)
	p := &readCINativePeer{name: name}
	pool := x.natives[name]
	pool.addr = l.Addr().String()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			if err := p.readCIExchange(conn); err != nil {
				t.Errorf("engine %s: %v", name, err)
			}
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		<-done
		for len(pool.idle) > 0 {
			_ = (<-pool.idle).Close()
		}
	})
	return p
}

func readCIServeTCP(t *testing.T, x *readCIRig) string {
	t.Helper()
	l := readCIListen(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- x.serveNative(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		_ = l.Close()
		if err := <-done; err != nil {
			t.Errorf("gateway shutdown: %v", err)
		}
	})
	return l.Addr().String()
}

func readCIDial(t *testing.T, addr string) net.Conn {
	t.Helper()
	dialer := net.Dialer{Timeout: 5 * time.Second}
	c, err := dialer.DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return c
}

// Encode the client's wire format independently of the gateway's frame helpers.
func readCISend(t *testing.T, c net.Conn, op byte, request string, want byte) string {
	t.Helper()
	length := 1 + len(request)
	if length < 1 || length > 4096 {
		t.Fatal("invalid test frame size")
		return ""
	}
	frame := make([]byte, 4+length)
	binary.LittleEndian.PutUint32(frame, uint32(length))
	frame[4] = op
	copy(frame[5:], request)
	if _, err := c.Write(frame); err != nil {
		t.Fatal(err)
	}
	var header [5]byte
	if _, err := io.ReadFull(c, header[:]); err != nil {
		t.Fatal(err)
	}
	size := binary.LittleEndian.Uint32(header[:])
	if size < 1 || size > 4096 {
		t.Fatalf("invalid frame length %d", size)
	}
	data := make([]byte, size-1)
	if _, err := io.ReadFull(c, data); err != nil {
		t.Fatal(err)
	}
	if header[4] != want {
		t.Fatalf("op %d: status %d, want %d: %s", op, header[4], want, data)
	}
	return string(data)
}

func TestReadCINative(t *testing.T) {
	x := readCISetup(t)
	a, b := readCIPeerTCP(t, x, "a"), readCIPeerTCP(t, x, "b")
	addr := readCIServeTCP(t, x)
	c := readCIDial(t, addr)
	readCISend(t, c, 0, "front", 0)
	x.readCISet(t, `INSERT INTO searchdb_hidden(job_id,revision) VALUES(45,2);
		INSERT INTO searchdb_dirty(target,job_id,revision,first_revision,removal) VALUES('b',22,1,1,true)`)
	for _, tc := range []struct {
		op      byte
		body    string
		filters int
	}{
		{1, "{}", 1},
		{2, "{}", 0},
		{3, `{"queries":[{"indexUid":"jobs"},{"indexUid":"companies"}]}`, 1},
		{4, `{"facets":[{},{}]}`, 3},
		{5, "{}", 0},
	} {
		got := readCISend(t, c, tc.op, tc.body, 0)
		if !strings.Contains(got, fmt.Sprintf(`"release":"b","op":%d`, tc.op)) || strings.Count(got, "id NOT IN [22,45]") != tc.filters {
			t.Fatalf("native route or filters: %s", got)
		}
	}
	if b.calls.Load() != 5 || a.calls.Load() != 0 {
		t.Fatal("unexpected engine reads")
	}
	b.status.Store(2)
	if got := readCISend(t, c, 1, "{}", 0); !strings.Contains(got, `"release":"a"`) || !strings.Contains(got, "id NOT IN [45]") {
		t.Fatalf("fallback to writer: %s", got)
	}
	x.readCISet(t, "UPDATE searchdb_rollout SET share=0")
	for _, tc := range []struct {
		engine uint32
		client byte
	}{{1, 1}, {2, 2}, {3, 3}, {9, 1}, {0, 0}} {
		a.status.Store(tc.engine)
		readCISend(t, c, 1, "{}", tc.client)
	}
	a.deny.Store(true)
	if got := readCISend(t, c, 1, "{}", 2); !strings.Contains(got, "SearchDB unavailable") {
		t.Fatalf("handshake denial: %s", got)
	}
	a.deny.Store(false)
	readCISend(t, c, 1, "{}", 0)
	x.readCISet(t, "UPDATE searchdb_rollout SET candidate_proven=true")
	b.status.Store(0)
	a.status.Store(2)
	if got := readCISend(t, c, 1, "{}", 0); !strings.Contains(got, `"release":"b"`) || !strings.Contains(got, "id NOT IN [22,45]") {
		t.Fatalf("failover exclusions: %s", got)
	}
}

func TestReadCINativeMalformed(t *testing.T) {
	x := readCISetup(t)
	a, b := readCIPeerTCP(t, x, "a"), readCIPeerTCP(t, x, "b")
	addr := readCIServeTCP(t, x)
	for _, hello := range []struct {
		op  byte
		key string
	}{{1, "front"}, {0, "wrong"}} {
		c := readCIDial(t, addr)
		readCISend(t, c, hello.op, hello.key, 1)
		if _, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
			t.Fatalf("unauthorized connection stayed open: %v", err)
		}
	}
	for _, size := range []uint32{0, 4097} {
		c := readCIDial(t, addr)
		var header [5]byte
		binary.LittleEndian.PutUint32(header[:], size)
		if _, err := c.Write(header[:]); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
			t.Fatalf("bad frame size %d: %v", size, err)
		}
	}
	c := readCIDial(t, addr)
	readCISend(t, c, 0, "front", 0)
	readCISend(t, c, 99, "{}", 1)
	readCISend(t, c, 3, `{"queries":[{"indexUid":"other"}]}`, 1)
	if a.calls.Load() != 0 || b.calls.Load() != 0 {
		t.Fatal("bad native request reached an engine")
	}
	readCISend(t, c, 1, "{}", 0)
}
