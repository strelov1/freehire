package handler

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/candidate/answerbank"
	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/screeninganswers"
	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
)

// The saved-answer tools of the signed-in MCP server: the person's answers to employers'
// screening questions, which automatic applications reuse on every form that asks.

func (h *assistantHandlers) answerBankListTool() assistant.Tool {
	return assistant.Tool{
		Name:  "answer_bank_list",
		Title: "List saved screening answers",
		Description: "List the person's saved answers to employers' open-ended screening questions " +
			"(\"Why do you want to work here?\", \"Desired start date?\"). Automatic applications reuse " +
			"them on every form that asks the same question, except an answer whose topic starts with " +
			"\"posting:\": a right-to-work or sponsorship answer belongs to the one application it was " +
			"saved for.",
		Effect: assistant.EffectReads,
		Schema: assistant.ClosedEmptySchema,
		Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
			if err := assistant.DecodeArgs(raw, &struct{}{}); err != nil {
				return nil, err
			}
			answers, err := h.answerBank.List(ctx, userID)
			if err != nil {
				return nil, err
			}
			return map[string]any{"answers": toBankedAnswerResponses(answers)}, nil
		},
	}
}

// answerBankSaveTool records an answer as the CANDIDATE's own (answerbank.AuthorCandidate), so
// it is sent on the next form that asks. The account server only ever acts for the person who
// approved the connection, and the description tells the agent to pass on their words rather
// than compose its own — the same rule screening_answers_set already carries.
func (h *assistantHandlers) answerBankSaveTool() assistant.Tool {
	return assistant.Tool{
		Name:  "answer_bank_save",
		Title: "Save a screening answer",
		Description: "Save the person's answer to one screening question an employer's form asks, so " +
			"automatic applications can send it — use the question's wording from auto_apply_get. The " +
			"answer is sent to employers in the person's name: pass on what THEY said, never an answer " +
			"you composed or guessed. Replaces an earlier answer to the same question. A question about " +
			"the right to work or visa sponsorship depends on the job's country, so it is answered for " +
			"one application: pass job_slug, and where the question lists options, ask which one is " +
			"true and pass that option's exact text.",
		Effect: assistant.EffectOverwrites,
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"question": map[string]any{"type": "string", "description": "The question as the form words it."},
				"answer":   map[string]any{"type": "string", "description": "The person's answer, in their words."},
				"job_slug": map[string]any{"type": "string", "description": "The application being answered. " +
					"Needed for a right-to-work or sponsorship question."},
			},
			"required":             []string{"question", "answer"},
			"additionalProperties": false,
		},
		Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
			var in struct {
				saveAnswerRequest
				JobSlug string `json:"job_slug"`
			}
			if err := assistant.DecodeArgs(raw, &in); err != nil {
				return nil, err
			}
			// Recalled nowhere, so a plain save would report a reuse that never happens.
			if !answertopic.Recallable(in.Question) {
				return h.saveApplicationAnswer(ctx, userID, in.JobSlug, in.Question, in.Answer)
			}
			if err := bankSaveError(h.answerBank.Save(ctx, userID, in.Question, in.Answer, answerbank.AuthorCandidate)); err != nil {
				return nil, toolError(err)
			}
			return map[string]any{"saved": true}, nil
		},
	}
}

// rightToWorkNeedsJob answers a right-to-work save that names no application.
const rightToWorkNeedsJob = "a right-to-work or sponsorship answer depends on the job's country, so it is never " +
	"reused on other forms: pass job_slug to answer it for one application, or use screening_answers_set to " +
	"record where the person may work and whether they need sponsorship"

// saveApplicationAnswer saves a right-to-work answer for the one application that asks it. It is
// refused unless the attempt asks that question and, where the form offers choices, the answer is
// one of them: anything else would be asked again with nothing to show for it. An agent's save also
// holds the attempt for the person's own approval.
func (h *assistantHandlers) saveApplicationAnswer(ctx context.Context, userID int64, slug, question, answer string) (any, error) {
	if slug == "" {
		return nil, fiber.NewError(fiber.StatusBadRequest, rightToWorkNeedsJob)
	}
	if err := h.requireAgentsMayApply(ctx, userID); err != nil {
		return nil, err
	}
	job, err := jobBySlugOrCode(ctx, h.queries, slug)
	if err != nil {
		return nil, slugToolError(slug, err)
	}
	info, err := autoApplyReviewInfoForJob(ctx, h.queries, userID, job.ID)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fiber.NewError(fiber.StatusNotFound, autoApplyNoAttemptMessage)
	}
	label, options, ok := askedQuestion(info, job.ID, question)
	if !ok {
		// There is no preview to look in while the form is read again, after a retry or a save.
		if info.Status == autoapply.StatusTailoring {
			return nil, fiber.NewError(fiber.StatusConflict,
				"this application's form is still being checked: try again in a few minutes")
		}
		return nil, fiber.NewError(fiber.StatusConflict,
			"this application is not asking that right now: use the question's wording from auto_apply_get")
	}
	picks := func(option string) bool { return strings.EqualFold(option, strings.TrimSpace(answer)) }
	if len(options) > 0 && !slices.ContainsFunc(options, picks) {
		return nil, fiber.NewError(fiber.StatusBadRequest,
			"the form takes only its own options: ask the person which one is true and pass its exact text: \""+
				strings.Join(options, `" or "`)+`"`)
	}
	// One write, so no worker pass sees the hold without the answer or the answer without the hold.
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		queries := h.queries.WithTx(tx)
		if !agentsMayApplyWaived(ctx) {
			held, err := queries.HoldAutoApplyForPerson(ctx, db.HoldAutoApplyForPersonParams{
				ID: info.QueueID, UserID: userID, LeaseSeconds: int64(config.LoadAutoApply().LeaseSeconds),
			})
			if err != nil {
				return err
			}
			if held == 0 {
				return fiber.NewError(fiber.StatusConflict,
					"this application is being sent or was decided on, so its answers can no longer change")
			}
		}
		bank := answerbank.NewStore(answerbank.NewQueriesRepository(queries))
		return bankSaveError(bank.SaveForPosting(ctx, userID, job.ID, label, answer, answerbank.AuthorCandidate))
	})
	if err != nil {
		return nil, toolError(err)
	}
	return map[string]any{"saved": true, "applies_to": "this application only"}, nil
}

// askedQuestion finds the attempt's question worded like question, open or already answered in
// its preview, with the wording the form uses and the choices it offers.
func askedQuestion(info *autoapply.AutoApplyReviewInfo, jobID int64, question string) (label string, options []string, ok bool) {
	want, keyed := answertopic.ForPosting(jobID, question)
	if !keyed {
		return "", nil, false
	}
	same := func(other string) bool {
		got, _ := answertopic.ForPosting(jobID, other)
		return got == want
	}
	if p := info.ResolvedPreview; p != nil {
		for _, q := range p.Pending {
			if same(q.Label) {
				return q.Label, q.Options, true
			}
		}
		for _, f := range p.Fields {
			if same(f.Label) {
				return f.Label, f.Options, true
			}
		}
	}
	for _, u := range info.Unmapped {
		if same(u.Label) {
			return u.Label, u.Options, true
		}
	}
	return "", nil, false
}

func (h *assistantHandlers) answerBankDeleteTool() assistant.Tool {
	return assistant.Tool{
		Name:        "answer_bank_delete",
		Title:       "Delete a screening answer",
		Description: "Delete one of the person's saved screening answers by the id answer_bank_list shows.",
		Effect:      assistant.EffectOverwrites,
		Schema: map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"id": map[string]any{"type": "integer"}},
			"required":             []string{"id"},
			"additionalProperties": false,
		},
		Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
			var in struct {
				ID int64 `json:"id"`
			}
			if err := assistant.DecodeArgs(raw, &in); err != nil {
				return nil, err
			}
			if err := h.answerBank.Delete(ctx, userID, in.ID); err != nil {
				if errors.Is(err, answerbank.ErrNotFound) {
					return nil, fiber.NewError(fiber.StatusNotFound, "no such answer")
				}
				return nil, err
			}
			return map[string]any{"deleted": true}, nil
		},
	}
}

func (h *assistantHandlers) screeningAnswersGetTool() assistant.Tool {
	return assistant.Tool{
		Name:  "screening_answers_get",
		Title: "Read screening answers",
		Description: "Read the person's answers to the six screening questions that repeat across " +
			"application forms: countries they may work in, visa sponsorship, desired salary, notice " +
			"period, relocation, and being 18 or older — plus privacy_consent, whether they agree to an " +
			"employer's privacy / personal-data terms being accepted for them on every application. A " +
			"missing field has not been stated.",
		Effect: assistant.EffectReads,
		Schema: assistant.ClosedEmptySchema,
		Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
			if err := assistant.DecodeArgs(raw, &struct{}{}); err != nil {
				return nil, err
			}
			answers, err := h.screeningAnswers.Get(ctx, userID)
			if errors.Is(err, screeninganswers.ErrNotFound) {
				return screeninganswers.Answers{}, nil
			}
			return answers, err
		},
	}
}
