package viewlog

import (
	"compress/gzip"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// LogFile is a rotated access-log file. The worker keys its cursor on a signature of
// the decompressed content, which survives logrotate's rename and later gzip, so a
// file is processed exactly once.
type LogFile struct {
	Path string
}

// RotatedFiles lists the access-log files logrotate has put aside in dir, newest first: base.1,
// then base.2.gz and up. The live `base` file is skipped because it is still being written, and
// so is any other name under the prefix, a copy somebody kept beside the log. A missing
// directory yields an empty list and no error, so the worker is a clean no-op where no logs
// exist (local/dev).
func RotatedFiles(dir, base string) ([]LogFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	byAge := map[int]LogFile{}
	for _, e := range entries {
		suffix, ok := strings.CutPrefix(e.Name(), base+".")
		if !ok || e.IsDir() {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(suffix, ".gz"))
		if err != nil {
			continue
		}
		// Both names of one file exist while it is being compressed. The plain one is the whole
		// one, and it sorts first.
		if _, seen := byAge[n]; !seen {
			byAge[n] = LogFile{Path: filepath.Join(dir, e.Name())}
		}
	}
	files := make([]LogFile, 0, len(byAge))
	for _, n := range slices.Sorted(maps.Keys(byAge)) {
		files = append(files, byAge[n])
	}
	return files, nil
}

// Open opens the file for reading, transparently decompressing a .gz. The returned
// closer closes both the gzip reader and the underlying file.
func (f LogFile) Open() (io.ReadCloser, error) {
	file, err := os.Open(f.Path)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(f.Path, ".gz") {
		return file, nil
	}
	zr, err := gzip.NewReader(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return gzipReadCloser{zr: zr, file: file}, nil
}

// gzipReadCloser closes the gzip reader and the underlying file together.
type gzipReadCloser struct {
	zr   *gzip.Reader
	file *os.File
}

func (g gzipReadCloser) Read(p []byte) (int, error) { return g.zr.Read(p) }

func (g gzipReadCloser) Close() error {
	err := g.zr.Close()
	if cerr := g.file.Close(); err == nil {
		err = cerr
	}
	return err
}
