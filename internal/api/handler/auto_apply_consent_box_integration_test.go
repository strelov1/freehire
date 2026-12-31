//go:build integration

package handler

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/api/atsapply"
	"github.com/strelov1/freehire/internal/api/candidateprofile"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/platform/db"
)

// A consent box only the page draws is answered for one application, whatever its words: the next
// employer may use the same ones. An upload takes no text at all.
func TestAnswerBankSave_AConsentBoxStaysWithItsApplicationAndAnUploadTakesNoText(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()

	box := atsapply.MergedField{ID: "candidate.agreements.0.consent", Kind: "checkbox_group", Required: true,
		Label: "J'accepte les termes et conditions."}
	upload := atsapply.MergedField{ID: "cover_letter", Kind: "file", Required: true, Label: "Cover letter"}
	preview := atsapply.PreviewAnswers([]atsapply.MergedField{box, upload}, map[string]string{}, true, atsapply.Facts{JobID: jobID})
	pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, preview))

	chatSave := applyChatSave(t, h, userID, jobID)
	if _, err := chatSave(map[string]string{"question": "Cover letter", "answer": "Dear team"}); err == nil ||
		!strings.Contains(err.Error(), "takes a file") {
		t.Errorf("text for an upload: err = %v, want a refusal", err)
	}
	if _, err := chatSave(map[string]string{"question": box.Label, "answer": "Yes"}); err != nil {
		t.Fatalf("chat save: %v", err)
	}
	var saved []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(topic) FROM screening_answer_bank WHERE user_id = $1`, userID).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || !strings.HasPrefix(saved[0], "posting:") {
		t.Errorf("saved topics = %v, want one, for this application only", saved)
	}
	got := resolvedForm(t, h, userID, jobID, box)
	if len(got.Pending) != 0 || len(got.Fields) != 1 || got.Fields[0].Value != "Yes" {
		t.Errorf("preview after the save = %+v, want the box ticked", got)
	}
}

// A yes or no to whether this posting's pay suits them says nothing about the next one's: an
// agent naming no application is refused, and one naming it saves it there alone. An upload whose
// label reads as a standard question takes no text either, and a "No" to a consent box says what
// it means.
func TestAnswerBankSave_AYesOrNoAboutOnePostingAndTheRefusalsThatGoWithIt(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)
	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}
	const fit = "Do your salary expectations fit our range of 40-50k?"
	const permit = "Please upload your work permit"
	const terms = "I accept the terms."
	preview := atsapply.PreviewAnswers([]atsapply.MergedField{
		{ID: "range", Kind: "select", Required: true, Label: fit,
			Options: []applyform.Option{{Label: "Yes", Value: "y"}, {Label: "No", Value: "n"}}},
		{ID: "permit", Kind: "file", Required: true, Label: permit},
		{ID: "candidate.agreements.0.consent", Kind: "checkbox_group", Required: true, Label: terms},
	}, map[string]string{}, true, atsapply.Facts{JobID: jobID})
	pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, preview))

	refused := func(args map[string]any, want string) {
		t.Helper()
		if text, failed := mcpc.call("answer_bank_save", args); !failed || !strings.Contains(text, want) {
			t.Errorf("save(%v) = %q failed=%v, want a refusal mentioning %q", args, text, failed, want)
		}
	}
	refused(map[string]any{"question": fit, "answer": "No"}, "job_slug")
	refused(map[string]any{"question": permit, "answer": "Yes", "job_slug": "mcp-gh-job"}, "takes a file")
	mcpc.ok("answer_bank_save", map[string]any{"question": fit, "answer": "No", "job_slug": "mcp-gh-job"})
	if got := mcpc.ok("answer_bank_save", map[string]any{"question": terms, "answer": "No", "job_slug": "mcp-gh-job"}); !strings.Contains(jsonText(t, got), "unticked") {
		t.Errorf("a no to a consent box = %v, want to be told what it means", got)
	}
	var shared int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM screening_answer_bank WHERE user_id = $1 AND topic NOT LIKE 'posting:%'`, userID).Scan(&shared); err != nil {
		t.Fatal(err)
	}
	if shared != 0 {
		t.Errorf("shared answers = %d, want every one of these kept to its application", shared)
	}
}

// A "no" given for one application is read before the shared answer, so a correction given for it
// has to replace it there too.
func TestAnswerBankSave_ACorrectionReplacesTheApplicationsOwnNo(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	notice := atsapply.MergedField{ID: "notice", Kind: "text", Required: true, Label: "What is your notice period?"}
	preview := atsapply.PreviewAnswers([]atsapply.MergedField{notice}, map[string]string{}, true, atsapply.Facts{JobID: jobID})
	pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, preview))

	chatSave := applyChatSave(t, h, userID, jobID)
	for _, answer := range []string{"No", "30 days"} {
		if _, err := chatSave(map[string]string{"question": notice.Label, "answer": answer}); err != nil {
			t.Fatalf("save %q: %v", answer, err)
		}
	}
	got := resolvedForm(t, h, userID, jobID, notice)
	if len(got.Fields) != 1 || got.Fields[0].Value != "30 days" {
		t.Errorf("preview after the correction = %+v, want 30 days", got)
	}
}

// Replacing an application's own answer changes what it sends, so an agent's save takes back the
// approval given before it.
func TestAnswerBankSave_AnAgentsCorrectionHoldsAnApprovedApplication(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)
	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}
	// This id is the profile's notice period, which would otherwise answer it.
	notice := atsapply.MergedField{ID: "notice_period", Kind: "text", Required: true, Label: "What is your notice period?"}
	preview := atsapply.PreviewAnswers([]atsapply.MergedField{notice}, map[string]string{}, true, atsapply.Facts{JobID: jobID})
	entryID := pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, preview))
	save := func(answer string) {
		t.Helper()
		mcpc.ok("answer_bank_save", map[string]any{"question": notice.Label, "answer": answer, "job_slug": "mcp-gh-job"})
	}
	save("No")
	if _, err := pool.Exec(ctx, `UPDATE auto_apply_queue SET review_decision = 'approved', reviewed_at = now() WHERE id = $1`, entryID); err != nil {
		t.Fatal(err)
	}
	save("30 days")
	var approved bool
	if err := pool.QueryRow(ctx, `SELECT review_decision IS NOT NULL FROM auto_apply_queue WHERE id = $1`, entryID).Scan(&approved); err != nil {
		t.Fatal(err)
	}
	if approved {
		t.Error("the application is still approved after its answer changed")
	}
	var shared string
	if err := pool.QueryRow(ctx, `SELECT answer FROM screening_answer_bank WHERE user_id = $1 AND topic = 'notice_period'`, userID).Scan(&shared); err != nil {
		t.Fatal(err)
	}
	if shared != "30 days" {
		t.Errorf("shared notice period = %q, want the value every other form reads", shared)
	}
	// The profile states another notice period, which the answer given for this application beats.
	sendable, err := h.answerBank.Sendable(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	profile := candidateprofile.Profile{BankAnswers: sendable, NoticePeriod: "60 days"}
	got := atsapply.PreviewAnswers([]atsapply.MergedField{notice}, profile.FieldsWithBankedAnswers(), false,
		atsapply.Facts{JobID: jobID})
	if len(got.Fields) != 1 || got.Fields[0].Value != "30 days" {
		t.Errorf("preview after the correction = %+v, want 30 days over the profile's 60", got)
	}
}

// A correction to a consent box stays with its application however little of the form is in
// sight, since a shared "yes" would answer the next employer's.
func TestAnswerBankSave_AConsentCorrectionIsNeverShared(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)
	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}
	box := atsapply.MergedField{ID: "candidate.agreements.0.consent", Kind: "checkbox_group", Required: true,
		Label: "I accept the terms."}
	preview := atsapply.PreviewAnswers([]atsapply.MergedField{box}, map[string]string{}, true, atsapply.Facts{JobID: jobID})
	entryID := pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, preview))
	save := func(answer string) {
		t.Helper()
		mcpc.ok("answer_bank_save", map[string]any{"question": box.Label, "answer": answer, "job_slug": "mcp-gh-job"})
	}
	exec := func(statement string) {
		t.Helper()
		if _, err := pool.Exec(ctx, statement, entryID); err != nil {
			t.Fatal(err)
		}
	}
	save("Yes")
	exec(`UPDATE auto_apply_queue SET review_decision = 'approved', reviewed_at = now() WHERE id = $1`)
	save("No")
	// The form is being read again: there is no preview at all.
	exec(`UPDATE auto_apply_queue SET resolved_preview = NULL, review_decision = NULL, reviewed_at = NULL WHERE id = $1`)
	save("Yes")

	var shared int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM screening_answer_bank WHERE user_id = $1 AND topic NOT LIKE 'posting:%'`, userID).Scan(&shared); err != nil {
		t.Fatal(err)
	}
	if shared != 0 {
		t.Errorf("shared answers = %d, want the consent kept to its application", shared)
	}
}
