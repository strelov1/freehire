//go:build integration

package handler

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/api/atsapply"
	"github.com/strelov1/freehire/internal/api/candidateprofile"
	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// The profile's salary is no range, so a salary dropdown asks whether theirs fits this posting: what
// they pick is kept for it.
func TestAnswerBankSave_ASalaryChoiceBelongsToOneApplication(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)

	const question = "What is your desired salary?"
	field := atsapply.MergedField{ID: "q", Label: question, Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "80000", Value: "1"}, {Label: "100000", Value: "2"}}}
	pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, resolvedForm(t, h, userID, jobID, field)))

	if _, err := applyChatSave(t, h, userID, jobID)(map[string]string{"question": question, "answer": "80000"}); err != nil {
		t.Fatalf("chat save: %v", err)
	}
	sendable, err := h.answerBank.Sendable(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	topic, _ := answertopic.ForPosting(jobID, question)
	if len(sendable) != 1 || sendable[topic] != "80000" {
		t.Fatalf("sendable = %v, want the pick kept for this posting", sendable)
	}
	answers := candidateprofile.Profile{BankAnswers: sendable}.FieldsWithBankedAnswers()
	answers["desired_salary"] = "120000 USD/year"
	got := atsapply.PreviewAnswers([]atsapply.MergedField{field}, answers, false, atsapply.Facts{JobID: jobID})
	if len(got.Fields) != 1 || got.Fields[0].Value != "80000" {
		t.Errorf("preview after the save = %+v, want the question answered", got)
	}

	// While the form is read again nobody can see its choices, so the pick must not be filed where
	// this application will never read it.
	if _, err := pool.Exec(ctx, `UPDATE auto_apply_queue SET resolved_preview = NULL WHERE job_id = $1`, jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := applyChatSave(t, h, userID, jobID)(map[string]string{"question": question, "answer": "100000"}); err == nil ||
		!strings.Contains(err.Error(), "still being checked") {
		t.Errorf("save while the form is re-read err = %v, want to be told to try again", err)
	}
	if after, err := h.answerBank.Sendable(ctx, userID); err != nil || len(after) != 1 {
		t.Errorf("sendable = %v err=%v, want nothing filed by the refused save", after, err)
	}

	// Without an application nobody knows whether the form offers choices: the answer is saved for
	// every form, and the agent is told that is not enough for one that does.
	saved := mcpc.ok("answer_bank_save", map[string]any{"question": "Are you based in London?", "answer": "Yes"})
	if saved["saved"] != true || saved["note"] == nil {
		t.Errorf("save of a pay or place question for no application = %v, want saved with a note", saved)
	}
}

// A monthly figure for a yearly question was reported as saved, and the question came back.
func TestAnswerBankSave_ASalaryTheFormCannotTakeIsRefused(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)

	yearly := atsapply.MergedField{ID: "q", Label: "Expected yearly salary", Kind: "text", Required: true}
	// Manatal reads a currency and a pay period from two selects beside the figure, and only the
	// field's id says it is one.
	manatal := atsapply.MergedField{ID: "expected_salary", Label: "What figure do you have in mind?", Kind: "text", Required: true}
	// With no application to hold it to, the question's own words still give the period away.
	for _, slug := range []string{"", "mcp-gh-job"} {
		args := map[string]any{"question": yearly.Label, "answer": "5000 USD/month"}
		if slug != "" {
			args["job_slug"] = slug
		}
		if text, failed := mcpc.call("answer_bank_save", args); !failed || !strings.Contains(text, "per year") {
			t.Errorf("an agent saving with job_slug %q = %q failed=%v, want a refusal naming the period", slug, text, failed)
		}
	}
	pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, resolvedForm(t, h, userID, jobID, yearly, manatal)))
	chatSave := applyChatSave(t, h, userID, jobID)

	for _, refused := range []struct{ question, answer, says string }{
		{yearly.Label, "5000 USD/month", "per year"},
		{manatal.Label, "120000", "currency"},
	} {
		args := map[string]any{"question": refused.question, "answer": refused.answer, "job_slug": "mcp-gh-job"}
		if text, failed := mcpc.call("answer_bank_save", args); !failed || !strings.Contains(text, refused.says) {
			t.Errorf("an agent saving %q = %q failed=%v, want a refusal naming %q", refused.answer, text, failed, refused.says)
		}
		_, err := chatSave(map[string]string{"question": refused.question, "answer": refused.answer})
		if err == nil || !strings.Contains(err.Error(), refused.says) {
			t.Errorf("the chat saving %q err = %v, want a refusal naming %q", refused.answer, err, refused.says)
		}
	}
	if sendable, err := h.answerBank.Sendable(ctx, userID); err != nil || len(sendable) != 0 {
		t.Fatalf("sendable = %v err=%v, want nothing saved by the refused calls", sendable, err)
	}

	for question, answer := range map[string]string{yearly.Label: "60000 USD/year", manatal.Label: "120000 USD/year"} {
		if _, err := chatSave(map[string]string{"question": question, "answer": answer}); err != nil {
			t.Fatalf("chat saving %q: %v", answer, err)
		}
	}
	if got := resolvedForm(t, h, userID, jobID, yearly, manatal); len(got.Pending) != 0 {
		t.Errorf("preview after the saves = %+v, want both questions answered", got)
	}
}
