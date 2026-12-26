package resumeextract

import (
	"fmt"
	"sync"

	"github.com/strelov1/freehire/internal/platform/llmschema"
)

// schemaName labels the shape in the provider's logs.
const schemaName = "structured_cv"

// requestSchema derives the schema once; it is a pure function of Structured.
var requestSchema = sync.OnceValues(func() (llmschema.Schema, error) {
	schema, err := llmschema.Of[Structured](
		// Asked as text, not an integer: the model rounds "5.9 years" to 6, while
		// truncInt keeps 5 (see flexdecode.go).
		llmschema.AsText("total_years"),
	)
	if err != nil {
		err = fmt.Errorf("resumeextract: build schema: %w", err)
	}

	return schema, err
})
