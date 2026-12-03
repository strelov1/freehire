package json_test

import (
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// A long flat slice of structs is not deep. Codec builds that miscount struct nesting under
// encoding/json/v2 (the Go 1.27 default) fail it with "exceeded max depth" past ~10,000
// elements, which broke facetd writes, the reindex facetd push and recount-companies.
func TestMarshalLongSliceOfStructs(t *testing.T) {
	type row struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	rows := make([]row, 25000)
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var back []row
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(back) != len(rows) {
		t.Fatalf("round trip: %d rows, want %d", len(back), len(rows))
	}
}
