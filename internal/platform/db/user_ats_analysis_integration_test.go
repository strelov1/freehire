//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/pgconv"
)

func TestATSReviewCacheRejectsAReplacedCV(t *testing.T) {
	q := New(startPostgres(t))
	ctx := context.Background()
	oldUpload := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	id := seedUserWithCV(t, q, "ats-review-replaced@example.test", oldUpload, time.Time{}, "")
	oldCache := SetUserATSAnalysisParams{
		ID: id, ResumeAtsAnalysis: []byte(`{"content_quality":20}`), ResumeUploadedAt: stamp(oldUpload),
	}
	if rows, err := q.SetUserATSAnalysis(ctx, oldCache); err != nil || rows != 1 {
		t.Fatalf("cache before replacement = %d, %v, want 1, nil", rows, err)
	}
	if err := q.SetUserResume(ctx, SetUserResumeParams{
		ID: id, ResumeObjectKey: pgconv.TextValid("resumes/replacement"),
	}); err != nil {
		t.Fatalf("replace CV: %v", err)
	}
	if rows, err := q.SetUserATSAnalysis(ctx, oldCache); err != nil || rows != 0 {
		t.Fatalf("late cache write = %d, %v, want 0, nil", rows, err)
	}
	if blob, err := q.GetUserATSAnalysis(ctx, id); err != nil || len(blob) != 0 {
		t.Fatalf("cached review for replacement = %s, %v, want empty", blob, err)
	}
}
