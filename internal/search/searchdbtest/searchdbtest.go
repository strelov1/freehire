// Package searchdbtest runs the SearchDB service for tests that need the real one.
package searchdbtest

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/modroot"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// Key opens every service that Start runs.
var Key = rand.Text()

var listeners = regexp.MustCompile(`^http=(127\.0\.0\.1:[0-9]+) native=(127\.0\.0\.1:[0-9]+)\n$`)

// Start runs the service over the folder state, on free loopback ports, and turns this process
// into its client. The test is skipped unless FREEHIRE_NATIVE_BIN is the path of the service.
// stop ends it as systemd would. Otherwise the end of the test does.
func Start(t *testing.T, state string, flags ...string) (endpoint string, stop func()) {
	t.Helper()
	bin := os.Getenv("FREEHIRE_NATIVE_BIN")
	if bin == "" {
		t.Skip("set FREEHIRE_NATIVE_BIN to the absolute path of the SearchDB service")
	}
	root, err := modroot.Find()
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"--state", state, "--http", "127.0.0.1:0", "--listen", "127.0.0.1:0"}, flags...)
	// The context of the test ends before its cleanup, which stops the service in order.
	//nolint:gosec // Whoever runs the test names the binary, and the test every argument.
	proc := exec.CommandContext(context.Background(), bin, args...)
	proc.Env = append(os.Environ(), "FREEHIRE_ADAPTER_KEY="+Key,
		"FREEHIRE_REGISTRY="+filepath.Join(root, "internal/dict/skillvec/registry.go"))
	proc.Stderr = os.Stderr
	out, err := proc.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	// A service that does not listen or does not stop must not hold the test.
	limit := func() *time.Timer { return time.AfterFunc(time.Minute, func() { _ = proc.Process.Kill() }) }
	stop = func() {
		if proc.ProcessState != nil {
			return
		}
		defer limit().Stop()
		if err := proc.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("signal SearchDB: %v", err)
		}
		if err := proc.Wait(); err != nil {
			t.Errorf("stop SearchDB: %v", err)
		}
	}
	t.Cleanup(stop)
	defer limit().Stop()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("start SearchDB: %v", err)
	}
	addrs := listeners.FindStringSubmatch(line)
	if len(addrs) != 3 {
		t.Fatalf("SearchDB listens on %q", line)
	}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", addrs[2])
	return "http://" + addrs[1], stop
}
