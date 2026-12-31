//go:build integration

package handler

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/api/atsapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/platform/json"
)

// A field the page shows with no label is reported by its id, and its options still bind the
// answer: compared by the empty label, one outside them was saved and then taken by no form.
func TestAnswerBankSave_AFieldWithNoLabelTakesOnlyItsOptions(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()

	field := atsapply.MergedField{ID: "country", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Chile", Value: "cl"}, {Label: "Peru", Value: "pe"}}}
	unmapped, err := json.Marshal(atsapply.Resolve([]atsapply.MergedField{field}, map[string]string{}, false).Unmapped)
	if err != nil {
		t.Fatal(err)
	}
	pendingReviewEntry(t, pool, queries, userID, jobID, `{"fields":[]}`)
	if _, err := pool.Exec(ctx, `UPDATE auto_apply_queue SET blocked_at = now(), unmapped = $2::jsonb WHERE job_id = $1`,
		jobID, unmapped); err != nil {
		t.Fatal(err)
	}

	chatSave := applyChatSave(t, h, userID, jobID)
	if _, err := chatSave(map[string]string{"question": "country", "answer": "Narnia"}); err == nil ||
		!strings.Contains(err.Error(), `"Chile" or "Peru"`) {
		t.Errorf("an answer outside the options: err = %v, want a refusal listing them", err)
	}
	if _, err := chatSave(map[string]string{"question": "country", "answer": "Peru"}); err != nil {
		t.Fatalf("chat save: %v", err)
	}
	got := resolvedForm(t, h, userID, jobID, field)
	if len(got.Pending) != 0 || len(got.Fields) != 1 || got.Fields[0].Value != "Peru" {
		t.Errorf("preview after the save = %+v, want the field answered", got)
	}
}
