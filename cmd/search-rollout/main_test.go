package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWrongArgumentsAreRefused(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB_MANIFEST", "")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "usage: search-rollout"},
		{[]string{"bogus"}, "usage: search-rollout"},
		{[]string{"share"}, "share needs a percentage"},
		{[]string{"share", "half"}, `parsing "half": invalid syntax`},
		{[]string{"status", "-bogus"}, "flag provided but not defined: -bogus"},
		{[]string{"rollback", "-manifest", "m.json", "a", "-to", "a"}, `unexpected argument "a"`},
		{[]string{"status"}, "-manifest is required"},
	} {
		err := run(tc.args)
		var mistake usageError
		if !errors.As(err, &mistake) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("run(%q) = %v, want a usage error with %q", tc.args, err, tc.want)
		}
	}
}

// A script sees the exit code, and only a real failure reaches the exception log.
func TestOnlyRealFailuresAreReported(t *testing.T) {
	var reports atomic.Int32
	collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reports.Add(1) }))
	defer collector.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", collector.URL+"/v1/logs")
	t.Setenv("FREEHIRE_SEARCHDB_MANIFEST", "")

	if code := runMain([]string{"bogus"}); code != 1 || reports.Load() != 0 {
		t.Errorf("a mistyped command: exit %d and %d reports, want 1 and none", code, reports.Load())
	}
	missing := filepath.Join(t.TempDir(), "manifest.json")
	if code := runMain([]string{"status", "-manifest", missing}); code != 1 || reports.Load() != 1 {
		t.Errorf("a failed command: exit %d and %d reports, want 1 and one", code, reports.Load())
	}
}
