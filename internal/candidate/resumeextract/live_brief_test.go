//go:build llmlive

package resumeextract

import (
	"context"
	"testing"
	"time"
)

// TestMeasure_BriefVersusFullExtract times the onboarding's Brief against the full
// transcription on the same CVs, over the configured model:
//
//	LLM_BASE_URL=… LLM_API_KEY=… LLM_MODEL=… go test -tags=llmlive ./internal/candidate/resumeextract/ -run BriefVersusFull -v
func TestMeasure_BriefVersusFullExtract(t *testing.T) {
	e := NewExtractor(liveClient(t))
	for name, path := range fixtures {
		t.Run(name, func(t *testing.T) {
			text := pdfText(t, path)
			for round := 1; round <= 3; round++ {
				start := time.Now()
				if _, err := e.Extract(context.Background(), text); err != nil {
					t.Fatalf("extract: %v", err)
				}
				full := time.Since(start)

				start = time.Now()
				b, err := e.ExtractBrief(context.Background(), text)
				if err != nil {
					t.Fatalf("brief: %v", err)
				}
				brief := time.Since(start)
				t.Logf("round %d: full=%v brief=%v (years=%d companies=%d headline=%t location=%t first_name=%t)",
					round, full.Round(10*time.Millisecond), brief.Round(10*time.Millisecond),
					b.TotalYears, len(b.Companies), b.Headline != "", b.Location != "", b.FirstName != "")
			}
		})
	}
}
