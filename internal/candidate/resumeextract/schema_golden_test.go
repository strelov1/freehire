package resumeextract

import (
	"testing"

	"github.com/strelov1/freehire/internal/platform/llmschematest"
)

func TestSchemaGolden(t *testing.T) {
	s, err := requestSchema()
	if err != nil {
		t.Fatal(err)
	}
	llmschematest.Golden(t, s)
}
