package handler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/platform/json"
)

type exportResumeReader struct {
	fakeStructuredResume
	firstReadErr error
	reads        int
}

func (r *exportResumeReader) CandidateOwned(context.Context, int64) (resume.Owned, error) {
	r.reads++
	if r.reads == 1 && r.firstReadErr != nil {
		return resume.Owned{}, r.firstReadErr
	}
	return resume.Owned{Headline: "Platform Engineer", HeadlineSet: true, SummarySet: true}, nil
}

func TestProfileExportRefusesFailedOwnedRead(t *testing.T) {
	fail := errors.New("owned profile unavailable")
	reader := &exportResumeReader{firstReadErr: fail}
	h := profileTransferHandlers{profile: &profileHandlers{resume: reader}, now: time.Now}
	doc, err := h.export(context.Background(), 1, map[string]bool{sectionAbout: true})

	if !errors.Is(err, fail) || doc.About != nil || reader.reads != 1 {
		t.Fatalf("got about=%+v, error=%v, reads=%d, want failed export after one read", doc.About, err, reader.reads)
	}
}

func TestProfileExportKeepsOwnedTextAndExplicitClear(t *testing.T) {
	reader := &exportResumeReader{}
	h := profileTransferHandlers{profile: &profileHandlers{resume: reader}, now: time.Now}
	doc, err := h.export(context.Background(), 1, map[string]bool{sectionAbout: true})

	if err != nil || doc.About == nil || reader.reads != 1 {
		t.Fatalf("got about=%+v, error=%v, reads=%d, want a single successful read", doc.About, err, reader.reads)
	}
	if doc.About.Headline == nil || *doc.About.Headline != "Platform Engineer" ||
		doc.About.Summary == nil || *doc.About.Summary != "" {
		t.Fatalf("expected the stored headline and explicitly cleared summary, got %+v", doc.About)
	}
}

func TestProfileImportRejectsUnsupportedVersions(t *testing.T) {
	for _, version := range []string{"-1", "0", "2", "null"} {
		t.Run(version, func(t *testing.T) {
			var doc profileDocument
			if err := json.Unmarshal([]byte(`{"version":`+version+`,"about":{"headline":""}}`), &doc); err != nil {
				t.Fatal(err)
			}
			var httpErr *fiber.Error
			if err := validateProfileDocument(doc); !errors.As(err, &httpErr) || httpErr.Code != fiber.StatusBadRequest {
				t.Fatalf("got %v, want 400", err)
			}
		})
	}
}
