//go:build integration

package handler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/dict/answertopic"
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

	// The apply chat names the job from its session, so the model passes no slug.
	var chatSave func(args map[string]string) (any, error)
	for _, tool := range h.assistantApplyTools(jobID) {
		if tool.Name != "answer_bank_save" {
			continue
		}
		if _, asks := tool.Schema["properties"].(map[string]any)["job_slug"]; asks {
			t.Error("the apply chat's answer_bank_save asks the model for job_slug")
		}
		run := tool.Run
		chatSave = func(args map[string]string) (any, error) {
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			return run(withPersonInBrowser(ctx), userID, raw)
		}
	}
	if chatSave == nil {
		t.Fatal("the apply chat has no answer_bank_save")
	}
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
