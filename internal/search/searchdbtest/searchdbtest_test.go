package searchdbtest

import (
	"os"
	"path/filepath"
	"testing"
)

// A script stands in for the service, which CI does not have.
func TestStartRunsTheServiceUntilStop(t *testing.T) {
	dir := t.TempDir()
	bin, stopped := filepath.Join(dir, "service"), filepath.Join(dir, "stopped")
	script := "#!/bin/sh\n" +
		"[ \"$1 $7\" = '--state --guard-drain' ] || exit 1\n" +
		"trap 'touch " + stopped + "; exit 0' TERM\n" +
		"echo http=127.0.0.1:1 native=127.0.0.1:2\n" +
		"while :; do sleep 0.01; done\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { //nolint:gosec // It has to be executable.
		t.Fatal(err)
	}
	t.Setenv("FREEHIRE_NATIVE_BIN", bin)

	endpoint, stop := Start(t, filepath.Join(dir, "state"), "--guard-drain")
	if native := os.Getenv("FREEHIRE_NATIVE_ADDR"); endpoint != "http://127.0.0.1:1" || native != "127.0.0.1:2" {
		t.Errorf("endpoint %q, native %q", endpoint, native)
	}
	if _, err := os.Stat(stopped); err == nil {
		t.Fatal("it ended before stop")
	}
	stop()
	if _, err := os.Stat(stopped); err != nil {
		t.Errorf("stop did not end it in order: %v", err)
	}
}
