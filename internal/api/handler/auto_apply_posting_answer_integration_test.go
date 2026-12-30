//go:build integration

package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/api/atsapply"
	"github.com/strelov1/freehire/internal/api/candidateprofile"
	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/candidate/answerbank"
	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
)

// A right-to-work answer is never recalled from the bank, so a plain save used to report success
// and the question came back on every retry. It is saved for the one application that asks it, and
// only as one of the options the form offers.
func TestAnswerBankSave_ARightToWorkAnswerBelongsToOneApplication(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)

	const question = "Are you currently authorized to work for any employer in the country outlined for this role?"
	const noSponsorship = "No, I can work for any employer in the offer location without sponsorship"
	const needSponsorship = "Yes, I require sponsorship for work authorization in the offer location"

	entryID := pendingReviewEntry(t, pool, queries, userID, jobID, `{"fields":[],"pending":[{"label":"`+question+
		`","will_draft_at_submission":false,"options":["`+noSponsorship+`","`+needSponsorship+`"]}]}`)

	save := func(args map[string]any) (string, bool) {
		t.Helper()
		return mcpc.call("answer_bank_save", args)
	}
	refused := func(args map[string]any, want string) {
		t.Helper()
		if text, failed := save(args); !failed || !strings.Contains(text, want) {
			t.Errorf("save(%v) = %q failed=%v, want a refusal mentioning %q", args, text, failed, want)
		}
	}

	// No application named: nothing would ever read it.
	refused(map[string]any{"question": question, "answer": needSponsorship}, "job_slug")
	// An agent outside the browser needs the account's switch to act on an application.
	refused(map[string]any{"question": question, "answer": needSponsorship, "job_slug": "mcp-gh-job"}, "turned off")
	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}
	// "Yes" names no option: it is the person who says which one is true.
	refused(map[string]any{"question": question, "answer": "Yes", "job_slug": "mcp-gh-job"}, needSponsorship)
	refused(map[string]any{"question": "Are you authorized to work in Peru?", "answer": "Yes", "job_slug": "mcp-gh-job"}, "not asking")

	if sendable, err := h.answerBank.Sendable(ctx, userID); err != nil || len(sendable) != 0 {
		t.Fatalf("sendable = %v err=%v, want nothing saved by the refused calls", sendable, err)
	}

	chatSave := applyChatSave(t, h, userID, jobID)
	if _, err := chatSave(map[string]string{"question": question, "answer": needSponsorship}); err != nil {
		t.Fatalf("chat save: %v", err)
	}

	sendable, err := h.answerBank.Sendable(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := answertopic.ForPosting(jobID, question)
	if len(sendable) != 1 || sendable[key] != needSponsorship {
		t.Fatalf("sendable = %v, want the picked option under this posting's key", sendable)
	}

	// held reads whether only the person may let the attempt go, and what they have decided.
	held := func() (personOnly bool, decision string) {
		t.Helper()
		err := pool.QueryRow(ctx, `SELECT person_review_required, coalesce(review_decision, '')
			FROM auto_apply_queue WHERE user_id = $1 AND job_id = $2`, userID, jobID).Scan(&personOnly, &decision)
		if err != nil {
			t.Fatal(err)
		}
		return personOnly, decision
	}
	if personOnly, _ := held(); personOnly {
		t.Error("the person's own answer in the chat held the attempt")
	}

	// An agent's answer would be picked up and sent by the preview pass on its own.
	agentAnswers := func(answer string) map[string]any {
		return map[string]any{"question": question, "answer": answer, "job_slug": "mcp-gh-job"}
	}
	approve := func() int64 {
		t.Helper()
		rows, err := queries.ApproveAutoApplyReview(ctx, entryID)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	setState := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE auto_apply_queue SET `+sql+` WHERE job_id = $1`, append([]any{jobID}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	// A preview pass is computing from the earlier answers when the agent saves.
	claim := time.Now().Truncate(time.Microsecond)
	setState(`claimed_at = $2`, claim)
	mcpc.ok("answer_bank_save", agentAnswers(noSponsorship))
	_, err = queries.SetAutoApplyResolvedPreview(ctx, db.SetAutoApplyResolvedPreviewParams{
		ID: entryID, ResolvedPreview: []byte(`{"fields":[]}`), ClaimedAt: pgtype.Timestamptz{Time: claim, Valid: true},
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("a preview computed before the agent's answer was written: err=%v", err)
	}
	if personOnly, _ := held(); !personOnly {
		t.Error("an agent's answer did not hold the attempt for the person")
	}
	// The preview on screen was read before the answer, so it cannot be approved.
	if rows := approve(); rows != 0 {
		t.Error("a preview read before the agent's answer was approved")
	}
	// With "confirm each" off, the preview pass approves an attempt that has nothing left to ask.
	if _, err := pool.Exec(ctx, `UPDATE users SET auto_apply_confirm_each = false WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	row, err := queries.SetAutoApplyResolvedPreview(ctx, db.SetAutoApplyResolvedPreviewParams{
		ID: entryID, ResolvedPreview: []byte(`{"fields":[]}`), NoQuestions: true,
	})
	if err != nil || row.AutoApproved {
		t.Errorf("preview pass after an agent's answer: approved=%v err=%v, want it left for the person", row.AutoApproved, err)
	}
	// Read again, it is the person's to approve.
	if rows := approve(); rows != 1 {
		t.Errorf("approve after the preview was read again = %d rows, want 1", rows)
	}

	// An approval given before the answer does not cover it.
	setState(`person_review_required = false, blocked_at = now(), unmapped = $2::jsonb`,
		`[{"id":"q","label":"`+question+`","required":true,"options":["`+noSponsorship+`","`+needSponsorship+`"]}]`)
	mcpc.ok("answer_bank_save", agentAnswers(needSponsorship))
	if personOnly, decision := held(); !personOnly || decision != "" {
		t.Errorf("blocked after approval: person only=%v decision=%q, want the approval taken back", personOnly, decision)
	}

	// While the form is read again there is no preview to answer in.
	setState(`blocked_at = NULL, unmapped = NULL, resolved_preview = NULL`)
	refused(agentAnswers(noSponsorship), "still being checked")

	// The submit pass is sending the approved attempt: nothing may change under it.
	setState(`review_decision = 'approved', claimed_at = now()`)
	rows, err := queries.HoldAutoApplyForPerson(ctx, db.HoldAutoApplyForPersonParams{ID: entryID, UserID: userID, LeaseSeconds: 60})
	if err != nil || rows != 0 {
		t.Errorf("hold during a submit: rows=%d err=%v, want it refused", rows, err)
	}
	if _, decision := held(); decision != "approved" {
		t.Errorf("decision = %q during a submit, want it kept", decision)
	}
}

// applyChatSave is answer_bank_save as the apply chat calls it for the person in their browser. The
// chat names the job from its session, so the model passes no slug.
func applyChatSave(t *testing.T, h *assistantHandlers, userID, jobID int64) func(args map[string]string) (any, error) {
	t.Helper()
	for _, tool := range h.assistantApplyTools(jobID) {
		if tool.Name != "answer_bank_save" {
			continue
		}
		if _, asks := tool.Schema["properties"].(map[string]any)["job_slug"]; asks {
			t.Error("the apply chat's answer_bank_save asks the model for job_slug")
		}
		return func(args map[string]string) (any, error) {
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			return tool.Run(withPersonInBrowser(context.Background()), userID, raw)
		}
	}
	t.Fatal("the apply chat has no answer_bank_save")
	return nil
}

// resolvedForm is what the preview pass makes of fields with the answers saved so far.
func resolvedForm(t *testing.T, h *assistantHandlers, userID, jobID int64, fields ...atsapply.MergedField) autoapply.ResolvedPreview {
	t.Helper()
	sendable, err := h.answerBank.Sendable(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	answers := candidateprofile.Profile{BankAnswers: sendable}.FieldsWithBankedAnswers()
	return atsapply.PreviewAnswers(fields, answers, false, atsapply.Facts{JobID: jobID})
}

func previewJSON(t *testing.T, preview autoapply.ResolvedPreview) string {
	t.Helper()
	raw, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A relocation question parks before the bank is read, so a plain save reached no form and the
// question came back on every retry. It is saved for the application that asks it, as one of the
// form's options, and closes the question there.
func TestAnswerBankSave_ARelocationAnswerClosesItsQuestion(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)
	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}

	const question = "Are you willing to relocate to Lisbon?"
	field := atsapply.MergedField{ID: "q", Label: question, Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Yes", Value: "1"}, {Label: "No", Value: "0"}}}
	pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, resolvedForm(t, h, userID, jobID, field)))

	save := func(args map[string]any) (string, bool) {
		t.Helper()
		return mcpc.call("answer_bank_save", args)
	}
	if text, failed := save(map[string]any{"question": question, "answer": "Yes"}); !failed ||
		!strings.Contains(text, "job_slug") || !strings.Contains(text, "screening_answers_set") {
		t.Errorf("save with no application = %q failed=%v, want a refusal naming job_slug and screening_answers_set", text, failed)
	}
	if text, failed := save(map[string]any{"question": question, "answer": "Sure, why not", "job_slug": "mcp-gh-job"}); !failed ||
		!strings.Contains(text, `"Yes" or "No"`) {
		t.Errorf("save of free text = %q failed=%v, want a refusal listing the options", text, failed)
	}
	if sendable, err := h.answerBank.Sendable(ctx, userID); err != nil || len(sendable) != 0 {
		t.Fatalf("sendable = %v err=%v, want nothing saved by the refused calls", sendable, err)
	}

	mcpc.ok("answer_bank_save", map[string]any{"question": question, "answer": "Yes", "job_slug": "mcp-gh-job"})

	got := resolvedForm(t, h, userID, jobID, field)
	if len(got.Pending) != 0 || len(got.Fields) != 1 || got.Fields[0].Value != "Yes" {
		t.Errorf("preview after the save = %+v, want the question answered", got)
	}
	var personOnly bool
	if err := pool.QueryRow(ctx, `SELECT person_review_required FROM auto_apply_queue WHERE job_id = $1`, jobID).Scan(&personOnly); err != nil || !personOnly {
		t.Errorf("person only = %v err=%v, want an agent's answer to hold the attempt", personOnly, err)
	}
}

// A dropdown takes only its own options, so free text saved for it answered nothing.
func TestAnswerBankSave_ADropdownTakesOnlyItsOptions(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)

	const question = "Which of our plans do you use?"
	field := atsapply.MergedField{ID: "q", Label: question, Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Free", Value: "f"}, {Label: "Paid", Value: "p"}}}
	open := resolvedForm(t, h, userID, jobID, field)
	if len(open.Pending) != 1 || len(open.Pending[0].Options) != 2 {
		t.Fatalf("preview = %+v, want the question open with its options", open)
	}
	pendingReviewEntry(t, pool, queries, userID, jobID, previewJSON(t, open))

	refusal := `"Free" or "Paid"`
	if text, failed := mcpc.call("answer_bank_save", map[string]any{"question": question, "answer": "The free one", "job_slug": "mcp-gh-job"}); !failed ||
		!strings.Contains(text, refusal) {
		t.Errorf("an agent's free text = %q failed=%v, want a refusal listing the options", text, failed)
	}
	chatSave := applyChatSave(t, h, userID, jobID)
	if _, err := chatSave(map[string]string{"question": question, "answer": "The free one"}); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Errorf("the chat's free text err = %v, want a refusal listing the options", err)
	}
	if sendable, err := h.answerBank.Sendable(ctx, userID); err != nil || len(sendable) != 0 {
		t.Fatalf("sendable = %v err=%v, want nothing saved by the refused calls", sendable, err)
	}

	if _, err := chatSave(map[string]string{"question": question, "answer": "paid"}); err != nil {
		t.Fatalf("chat save: %v", err)
	}
	// It is a question every form may ask, so it serves them all, not this posting alone.
	sendable, err := h.answerBank.Sendable(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	topic, _ := answertopic.Of(question)
	if len(sendable) != 1 || sendable[topic] != "paid" {
		t.Fatalf("sendable = %v, want the option in the general bank", sendable)
	}
	got := resolvedForm(t, h, userID, jobID, field)
	if len(got.Pending) != 0 || len(got.Fields) != 1 || got.Fields[0].Value != "Paid" {
		t.Errorf("preview after the save = %+v, want the question answered", got)
	}

	// Worded as nothing this application asks, it closes nothing here: the agent is told.
	saved := mcpc.ok("answer_bank_save", map[string]any{"question": "What plan are you on?", "answer": "Paid", "job_slug": "mcp-gh-job"})
	if saved["saved"] != true || saved["note"] == nil {
		t.Errorf("save of a question not asked here = %v, want saved with a note", saved)
	}
	// Given for no application, there is no form to hold it to.
	if saved := mcpc.ok("answer_bank_save", map[string]any{"question": question, "answer": "Whatever"}); saved["note"] != nil {
		t.Errorf("save for no application = %v, want it plain", saved)
	}
}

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

// Without an application's answer the stored facts may answer otherwise than the person approved, so
// an agent's delete sends the application back to them.
func TestAnswerBankDelete_AnApplicationsAnswerIsNotTakenFromUnderIt(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)
	pendingReviewEntry(t, pool, queries, userID, jobID, `{"fields":[]}`)

	const question = "Are you willing to relocate to Lisbon?"
	saved := func(save func() error) int64 {
		t.Helper()
		if err := save(); err != nil {
			t.Fatal(err)
		}
		answers, err := h.answerBank.List(ctx, userID)
		if err != nil || len(answers) != 1 {
			t.Fatalf("bank = %v err=%v, want the one answer just saved", answers, err)
		}
		return answers[0].ID
	}
	forPosting := func(job int64) func() error {
		return func() error {
			return h.answerBank.SaveForPosting(ctx, userID, job, question, "Yes", answerbank.AuthorCandidate)
		}
	}
	// setState puts the attempt where one step of this test needs it, not yet held.
	setState := func(decision string, beingSent, mayHaveArrived bool) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE auto_apply_queue SET person_review_required = false, preview_version = 0,
			review_decision = NULLIF($2, ''), claimed_at = CASE WHEN $3 THEN now() END,
			failed_at = CASE WHEN $4 THEN now() END, submit_uncertain_at = CASE WHEN $4 THEN now() END
			WHERE job_id = $1`, jobID, decision, beingSent, mayHaveArrived); err != nil {
			t.Fatal(err)
		}
	}
	check := func(wantHeld bool, wantDecision string, wantAnswers int) {
		t.Helper()
		var held bool
		var decision string
		var version int32
		if err := pool.QueryRow(ctx, `SELECT person_review_required, coalesce(review_decision, ''), preview_version
			FROM auto_apply_queue WHERE job_id = $1`, jobID).Scan(&held, &decision, &version); err != nil {
			t.Fatal(err)
		}
		if held != wantHeld || decision != wantDecision || (version == -1) != wantHeld {
			t.Errorf("held=%v decision=%q preview_version=%d, want held=%v decision=%q", held, decision, version, wantHeld, wantDecision)
		}
		if answers, err := h.answerBank.List(ctx, userID); err != nil || len(answers) != wantAnswers {
			t.Errorf("bank = %v err=%v, want %d answers", answers, err, wantAnswers)
		}
	}

	// Approved and waiting to be sent: the approval covered the answer, so it is taken back.
	id := saved(forPosting(jobID))
	setState("approved", false, false)
	mcpc.ok("answer_bank_delete", map[string]any{"id": id})
	check(true, "", 0)

	// The submit pass is sending it: nothing may change under it.
	id = saved(forPosting(jobID))
	setState("approved", true, false)
	if text, failed := mcpc.call("answer_bank_delete", map[string]any{"id": id}); !failed || !strings.Contains(text, "being sent") {
		t.Errorf("delete during a submit = %q failed=%v, want it refused", text, failed)
	}
	check(false, "approved", 1)

	// Nothing more is sent for a declined attempt, or one the employer may already hold.
	for _, over := range []struct {
		decision       string
		mayHaveArrived bool
	}{{"declined", false}, {"approved", true}} {
		setState(over.decision, false, over.mayHaveArrived)
		mcpc.ok("answer_bank_delete", map[string]any{"id": id})
		check(false, over.decision, 0)
		id = saved(forPosting(jobID))
	}

	// The person in their own browser is the one who approves: nothing to hold.
	setState("", false, false)
	raw, err := json.Marshal(map[string]any{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.answerBankDeleteTool().Run(withPersonInBrowser(ctx), userID, raw); err != nil {
		t.Fatalf("the person's delete: %v", err)
	}
	check(false, "", 0)

	// An answer no application holds, and one every form may use, are deleted as before.
	mcpc.ok("answer_bank_delete", map[string]any{"id": saved(forPosting(jobID + 1000))})
	mcpc.ok("answer_bank_delete", map[string]any{"id": saved(func() error {
		return h.answerBank.Save(ctx, userID, "Why us?", "I like the product.", answerbank.AuthorCandidate)
	})})
	check(false, "", 0)

	// The HTTP route is a second way in (the CLI, with an API key), held to the same rule.
	iss := auth.NewIssuer("test-secret", time.Hour)
	app, _ := newAnswerBankApp(pool, iss)
	token, err := iss.Issue(userID, testTokenVersion)
	if err != nil {
		t.Fatal(err)
	}
	overHTTP := saved(forPosting(jobID))
	setState("approved", false, false)
	resp := assistantRequest(t, app, fiber.MethodDelete, fmt.Sprintf("/api/v1/me/answer-bank/%d", overHTTP), token, nil)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("HTTP delete status = %d, want 200", resp.StatusCode)
	}
	check(true, "", 0)

	if text, failed := mcpc.call("answer_bank_delete", map[string]any{"id": id}); !failed || !strings.Contains(text, "no such answer") {
		t.Errorf("delete of a deleted answer = %q failed=%v, want not found", text, failed)
	}
}

// pendingReviewEntry starts an attempt and leaves it awaiting review with preview.
func pendingReviewEntry(t *testing.T, pool *pgxpool.Pool, queries *db.Queries, userID, jobID int64, preview string) int64 {
	t.Helper()
	ctx := context.Background()
	var entryID int64
	if err := pool.QueryRow(ctx, `INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2) RETURNING id`, userID, jobID).Scan(&entryID); err != nil {
		t.Fatal(err)
	}
	var cv uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO cvs (user_id, title, data) VALUES ($1, 'Tailored', '{}') RETURNING id`, userID).Scan(&cv); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.SetAutoApplyTailoredCV(ctx, db.SetAutoApplyTailoredCVParams{ID: entryID, TailoredCvID: &cv}); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.SetAutoApplyResolvedPreview(ctx, db.SetAutoApplyResolvedPreviewParams{ID: entryID, ResolvedPreview: []byte(preview)}); err != nil {
		t.Fatal(err)
	}
	return entryID
}
