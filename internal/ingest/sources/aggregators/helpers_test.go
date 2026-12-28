package aggregators

import (
	"os"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

// readFixture returns a file, given by its path from this directory.
func readFixture(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // a fixture the test names
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func jobsByID(jobs []kit.Job) map[string]kit.Job {
	out := map[string]kit.Job{}
	for _, j := range jobs {
		out[j.ExternalID] = j
	}
	return out
}
