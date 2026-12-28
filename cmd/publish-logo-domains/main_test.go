package main

import "testing"

func TestOutputPathTrimsWhitespace(t *testing.T) {
	// A trailing newline in an EnvironmentFile line would otherwise become part of the
	// path, and the resulting file would be invisible to the proxy under its real name.
	t.Setenv("LOGO_DOMAIN_MAP_OUT", "  /tmp/domains.json\n")
	if got, want := outputPath(), "/tmp/domains.json"; got != want {
		t.Errorf("outputPath() = %q, want %q", got, want)
	}
}
