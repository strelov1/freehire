package viewlog

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRotatedFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeGz := func(name, content string) {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write([]byte(content))
		_ = zw.Close()
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("access.log", "LIVE")
	write("access.log.1", "ONE")
	// Being compressed right now: the .gz is not whole yet.
	write("access.log.2", "TWO")
	write("access.log.2.gz", "half a gzip")
	writeGz("access.log.3.gz", "THREE")
	writeGz("access.log.10.gz", "TEN")
	// A copy kept by hand: it may hold a day applied under its own number.
	writeGz("access.log.20261105-kept.gz", "KEPT")
	write("error.log", "unrelated")

	files, err := RotatedFiles(dir, "access.log")
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, f := range files {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("Open(%s): %v", f.Path, err)
		}
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("read %s: %v", f.Path, err)
		}
		rc.Close()
		got = append(got, filepath.Base(f.Path)+"="+string(b))
	}
	want := []string{"access.log.1=ONE", "access.log.2=TWO", "access.log.3.gz=THREE", "access.log.10.gz=TEN"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v: newest first, each file once, no live file or kept copy", got, want)
	}
}

func TestRotatedFilesMissingDir(t *testing.T) {
	files, err := RotatedFiles(filepath.Join(t.TempDir(), "nope"), "access.log")
	if err != nil {
		t.Fatalf("missing dir should be a clean empty result, got err %v", err)
	}
	if len(files) != 0 {
		t.Errorf("got %d files for missing dir, want 0", len(files))
	}
}
