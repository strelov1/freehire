package handler

import (
	"context"
	"errors"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/candidate/answerbank"
	"github.com/strelov1/freehire/internal/ingest/screeninganswers"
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
			"them on every form that asks the same question.",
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
			"you composed or guessed. Replaces an earlier answer to the same question.",
		Effect: assistant.EffectOverwrites,
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"question": map[string]any{"type": "string", "description": "The question as the form words it."},
				"answer":   map[string]any{"type": "string", "description": "The person's answer, in their words."},
			},
			"required":             []string{"question", "answer"},
			"additionalProperties": false,
		},
		Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
			var in saveAnswerRequest
			if err := assistant.DecodeArgs(raw, &in); err != nil {
				return nil, err
			}
			if err := bankSaveError(h.answerBank.Save(ctx, userID, in.Question, in.Answer, answerbank.AuthorCandidate)); err != nil {
				return nil, toolError(err)
			}
			return map[string]any{"saved": true}, nil
		},
	}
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
