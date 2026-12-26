// Package llmschematest is the test support for schemas sent to a model.
package llmschematest

import (
	"os"
	"reflect"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// Golden pins schema, the document sent to the model, against testdata/schema.golden.json of
// the calling package: it is an LLM contract, so any change to it must be deliberate. Compared
// as decoded JSON, so key order is irrelevant. Regenerate with UPDATE_GOLDEN=1.
func Golden(t *testing.T, schema any) {
	t.Helper()
	const path = "testdata/schema.golden.json"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		b, _ := json.MarshalIndent(schema, "", "  ")
		if err := os.MkdirAll("testdata", 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(schema)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("schema drifted from golden\n got: %s", b)
	}
}
