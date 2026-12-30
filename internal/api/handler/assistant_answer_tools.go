package handler

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/api/atsapply"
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
			"\"posting:\": it was given for one application and is used only there.",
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
			"you composed or guessed. Replaces an earlier answer to the same question; where that was given " +
			"for one application, it goes back to the person for approval. Where the " +
			"application lists options for the question, only one option's exact text is taken. " +
			"Questions about the right to work or visa sponsorship, relocation or on-site work, " +
			"demographics or nationality, English level and where they heard about the job, and any " +
			"question with options about their salary or where they are, are answered for one application " +
			"at a time: pass job_slug. So is a question auto_apply_get marks this_application_only (a " +
			"consent box on the employer's page). A question it marks needs_file takes no text.",
		Effect: assistant.EffectOverwrites,
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"question": map[string]any{"type": "string", "description": "The question as the form words it."},
				"answer":   map[string]any{"type": "string", "description": "The person's answer, in their words."},
				"job_slug": map[string]any{"type": "string", "description": "The application being answered. " +
					"Pass it whenever you answer an application's question, so the answer is checked " +
					"against that form; needed for a question answered for one application at a time."},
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
			// Kept for the one application that asks: a plain save would report a reuse that never happens.
			if atsapply.AnsweredPerPosting(in.Question, false) || atsapply.YesNoForOnePosting(in.Question, in.Answer) {
				return h.saveApplicationAnswer(ctx, userID, in.JobSlug, in.Question, in.Answer)
			}
			return h.saveBankedAnswer(ctx, userID, in.JobSlug, in.Question, in.Answer)
		},
	}
}

// questionNotListed tells an agent that what it just saved answers nothing this application lists.
const questionNotListed = "saved, but this application lists no question worded like that: to answer one it " +
	"asks, save again with the exact wording from auto_apply_get"

// needsFileAnswer refuses text for an upload: saved, the question would only be asked again.
const needsFileAnswer = "this question takes a file, which a saved answer cannot send: tell the person " +
	"to apply on the employer's page themselves, or cancel this application"

// consentRefused tells an agent what a "No" to a consent box means: saved, the box stays unticked.
const consentRefused = "saved: the employer's form will not take this application with that box " +
	"unticked, so tell the person, and cancel the application if they will not agree"

// choicesNeedJob tells an agent that what it just saved may not reach a form offering choices.
const choicesNeedJob = "saved, but a form that lists options for this question takes the answer only for " +
	"one application: to answer one, save again with job_slug"

// saveBankedAnswer saves an answer that serves every form asking the question. Given for one
// application (slug), it is first held to the choices that application's form takes, which may show
// that the answer holds for that posting only (atsapply.AnsweredPerPosting).
func (h *assistantHandlers) saveBankedAnswer(ctx context.Context, userID int64, slug, question, answer string) (any, error) {
	saved := map[string]any{"saved": true}
	heldToForm := false
	if slug != "" {
		jobID, info, err := h.attemptOnJob(ctx, userID, slug)
		if err != nil {
			return nil, err
		}
		if info != nil {
			heldToForm = true
			q, asked := askedQuestion(info, jobID, question)
			if q.NeedsFile {
				return nil, fiber.NewError(fiber.StatusBadRequest, needsFileAnswer)
			}
			shown := info.ResolvedPreview != nil || len(info.Unmapped) > 0
			// Only the form says whether it offers choices. While none of its questions are there to
			// look in, take it that it may: saveApplicationAnswer then says to try again, rather than
			// filing the answer where it may never be read.
			if q.ThisApplicationOnly || atsapply.AnsweredPerPosting(question, len(q.options) > 0 || !shown) {
				return h.saveApplicationAnswer(ctx, userID, slug, question, answer)
			}
			if !asked {
				q.label = question
			}
			if err := formTakes(q, answer); err != nil {
				return nil, err
			}
			// An answer this application has of its own, such as an earlier "No", is read before
			// the shared one, so a newer one replaces both. That changes what the application sends,
			// an approved one too, so it takes the same permission and hold as its own answers.
			own, err := h.hasPostingAnswer(ctx, userID, jobID, question)
			if err != nil {
				return nil, toolError(err)
			}
			if own && info.Status != autoapply.StatusDeclined {
				if err := h.requireAgentsMayApply(ctx, userID); err != nil {
					return nil, err
				}
				// Only a value is every other form's too. Anything else stays with this application,
				// a consent box above all, whose mark is out of sight with its preview.
				share := atsapply.ValueIsShared(question, answer)
				if err := h.writeApplicationAnswer(ctx, userID, info.QueueID, jobID, question, answer, share); err != nil {
					return nil, toolError(err)
				}
				if !share {
					saved["applies_to"] = "this application only"
				}
				return saved, nil
			}
			if !asked && shown {
				saved["note"] = questionNotListed
			}
		}
	}
	if !heldToForm {
		// There is no form to hold it to, but the question's own words say what pay it asks for.
		if err := formTakes(askedField{label: question}, answer); err != nil {
			return nil, err
		}
	}
	if slug == "" && atsapply.AnsweredPerPosting(question, true) {
		saved["note"] = choicesNeedJob
	}
	if err := bankSaveError(h.answerBank.Save(ctx, userID, question, answer, answerbank.AuthorCandidate)); err != nil {
		return nil, toolError(err)
	}
	return saved, nil
}

// hasPostingAnswer reports whether the bank holds an answer to question for this posting alone.
func (h *assistantHandlers) hasPostingAnswer(ctx context.Context, userID, jobID int64, question string) (bool, error) {
	topic, keyed := answertopic.ForPosting(jobID, question)
	if !keyed {
		return false, nil
	}
	held, err := h.answerBank.List(ctx, userID)
	return slices.ContainsFunc(held, func(a answerbank.Answer) bool { return a.Topic == topic }), err
}

// attemptOnJob reads the job behind slug and the caller's live attempt on it, nil when there is none.
func (h *assistantHandlers) attemptOnJob(ctx context.Context, userID int64, slug string) (int64, *autoapply.AutoApplyReviewInfo, error) {
	job, err := jobBySlugOrCode(ctx, h.queries, slug)
	if err != nil {
		return 0, nil, slugToolError(slug, err)
	}
	info, err := autoApplyReviewInfoForJob(ctx, h.queries, userID, job.ID)
	return job.ID, info, err
}

// formTakes refuses an answer the question's form would not take, since saved it would only be
// asked again: none of its choices where it has them, else a pay figure it would not read.
func formTakes(q askedField, answer string) error {
	if len(q.options) == 0 {
		if reason := atsapply.SalaryFigureRefusal(q.id, q.label, answer); reason != "" {
			return fiber.NewError(fiber.StatusBadRequest,
				reason+": ask the person for the figure that way, do not convert it yourself")
		}
		return nil
	}
	picks := func(option string) bool { return strings.EqualFold(option, strings.TrimSpace(answer)) }
	if slices.ContainsFunc(q.options, picks) {
		return nil
	}
	return fiber.NewError(fiber.StatusBadRequest,
		"the form takes only its own options: ask the person which one is true and pass its exact text: \""+
			strings.Join(q.options, `" or "`)+`"`)
}

// postingAnswerNeedsJob answers a save that names no application for a question answered per posting.
const postingAnswerNeedsJob = "this question is answered for one application at a time, since what is true " +
	"depends on the job, and is never reused on other forms: pass job_slug. To record where the person may work, " +
	"whether they need sponsorship or whether they are willing to relocate for every application, use " +
	"screening_answers_set"

// saveApplicationAnswer saves an answer for the one application that asks it
// (atsapply.AnsweredPerPosting). It is refused unless the attempt asks that question and, where the
// form offers choices, the answer is one of them: anything else would be asked again with nothing to
// show for it. An agent's save also holds the attempt for the person's own approval.
func (h *assistantHandlers) saveApplicationAnswer(ctx context.Context, userID int64, slug, question, answer string) (any, error) {
	if slug == "" {
		return nil, fiber.NewError(fiber.StatusBadRequest, postingAnswerNeedsJob)
	}
	if err := h.requireAgentsMayApply(ctx, userID); err != nil {
		return nil, err
	}
	jobID, info, err := h.attemptOnJob(ctx, userID, slug)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fiber.NewError(fiber.StatusNotFound, autoApplyNoAttemptMessage)
	}
	q, ok := askedQuestion(info, jobID, question)
	if !ok {
		// There is no preview to look in while the form is read again, after a retry or a save.
		if info.Status == autoapply.StatusTailoring {
			return nil, fiber.NewError(fiber.StatusConflict,
				"this application's form is still being checked: try again in a few minutes")
		}
		return nil, fiber.NewError(fiber.StatusConflict,
			"this application is not asking that right now: use the question's wording from auto_apply_get")
	}
	// A label such as "Upload your work permit" is per posting by its words alone, and reaches
	// here without the check saveBankedAnswer makes.
	if q.NeedsFile {
		return nil, fiber.NewError(fiber.StatusBadRequest, needsFileAnswer)
	}
	if err := formTakes(q, answer); err != nil {
		return nil, err
	}
	if err := h.writeApplicationAnswer(ctx, userID, info.QueueID, jobID, q.label, answer, false); err != nil {
		return nil, toolError(err)
	}
	saved := map[string]any{"saved": true, "applies_to": "this application only"}
	if q.ThisApplicationOnly && strings.EqualFold(strings.TrimSpace(answer), "no") {
		saved["note"] = consentRefused
	}
	return saved, nil
}

// writeApplicationAnswer stores an answer for one application, and for every other form too where
// share says so. An agent's save holds the attempt for the person in the same transaction, so no
// worker pass sees the hold without the answer or the answer without the hold.
func (h *assistantHandlers) writeApplicationAnswer(ctx context.Context, userID, queueID, jobID int64, question, answer string, share bool) error {
	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		queries := h.queries.WithTx(tx)
		if !agentsMayApplyWaived(ctx) {
			if err := holdForPerson(ctx, queries, userID, queueID); err != nil {
				return err
			}
		}
		bank := answerbank.NewStore(answerbank.NewQueriesRepository(queries))
		if share {
			if err := bankSaveError(bank.Save(ctx, userID, question, answer, answerbank.AuthorCandidate)); err != nil {
				return err
			}
		}
		return bankSaveError(bank.SaveForPosting(ctx, userID, jobID, question, answer, answerbank.AuthorCandidate))
	})
}

// holdForPerson makes an attempt wait for the person's own approval, in the transaction that changes
// what it would send. It refuses while the submit pass holds the attempt.
func holdForPerson(ctx context.Context, queries *db.Queries, userID, queueID int64) error {
	held, err := queries.HoldAutoApplyForPerson(ctx, db.HoldAutoApplyForPersonParams{
		ID: queueID, UserID: userID, LeaseSeconds: int64(config.LoadAutoApply().LeaseSeconds),
	})
	if err != nil {
		return err
	}
	if held == 0 {
		return fiber.NewError(fiber.StatusConflict,
			"this application is being sent or was decided on, so its answers can no longer change")
	}
	return nil
}

// askedField is one question of an attempt: the form's id and wording for it, the choices it
// offers and what a saved answer cannot do for it.
type askedField struct {
	autoapply.AnswerLimits
	id, label string
	options   []string
}

// askedQuestion finds the attempt's question worded like question, open or already answered in
// its preview.
func askedQuestion(info *autoapply.AutoApplyReviewInfo, jobID int64, question string) (askedField, bool) {
	want, keyed := answertopic.ForPosting(jobID, question)
	if !keyed {
		return askedField{}, false
	}
	same := func(other string) bool {
		got, _ := answertopic.ForPosting(jobID, other)
		return got == want
	}
	if p := info.ResolvedPreview; p != nil {
		for _, q := range p.Pending {
			if same(q.Label) {
				return askedField{AnswerLimits: q.AnswerLimits, id: q.ID, label: q.Label, options: q.Options}, true
			}
		}
		for _, f := range p.Fields {
			if same(f.Label) {
				return askedField{AnswerLimits: f.AnswerLimits, id: f.ID, label: f.Label, options: f.Options}, true
			}
		}
	}
	for _, u := range info.Unmapped {
		// A field with no label goes by its id, as the resolver and the preview word it.
		if wording := cmp.Or(u.Label, u.ID); same(wording) {
			// A question recorded before it was marked is still a consent box by its id.
			q := askedField{AnswerLimits: u.AnswerLimits, id: u.ID, label: wording, options: u.Options}
			q.ThisApplicationOnly = q.ThisApplicationOnly || atsapply.IsPageConsentBoxID(u.ID)
			return q, true
		}
	}
	return askedField{}, false
}

func (h *assistantHandlers) answerBankDeleteTool() assistant.Tool {
	return assistant.Tool{
		Name:  "answer_bank_delete",
		Title: "Delete a screening answer",
		Description: "Delete one of the person's saved screening answers by the id answer_bank_list shows. " +
			"Deleting an answer given for one application sends that application back to the person for " +
			"approval, and is refused while it is being sent.",
		Effect: assistant.EffectOverwrites,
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
			if err := deleteBankedAnswer(ctx, h.pool, h.queries, userID, in.ID); err != nil {
				if errors.Is(err, answerbank.ErrNotFound) {
					return nil, fiber.NewError(fiber.StatusNotFound, "no such answer")
				}
				return nil, toolError(err)
			}
			return map[string]any{"deleted": true}, nil
		},
	}
}

// deleteBankedAnswer removes one saved answer, for the MCP tool and the HTTP route. Without the
// answer an application was given, the stored facts may answer otherwise than the person approved,
// so a delete from anywhere but their own chat also holds that application for them, in one
// transaction.
func deleteBankedAnswer(ctx context.Context, pool *pgxpool.Pool, q *db.Queries, userID, id int64) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		queries := q.WithTx(tx)
		bank := answerbank.NewStore(answerbank.NewQueriesRepository(queries))
		if !agentsMayApplyWaived(ctx) {
			if err := holdApplicationGiven(ctx, queries, bank, userID, id); err != nil {
				return err
			}
		}
		return bank.Delete(ctx, userID, id)
	})
}

// holdApplicationGiven holds for the person the live attempt that saved answer id was given to, if
// any. A declined attempt, and one the employer may already hold, send nothing more.
func holdApplicationGiven(ctx context.Context, queries *db.Queries, bank *answerbank.Store, userID, id int64) error {
	answers, err := bank.List(ctx, userID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(answers, func(a answerbank.Answer) bool { return a.ID == id })
	if at < 0 {
		return nil
	}
	jobID, ok := answertopic.PostingOf(answers[at].Topic)
	if !ok {
		return nil
	}
	row, err := queries.GetAutoApplyQueueEntryForJob(ctx, db.GetAutoApplyQueueEntryForJobParams{UserID: userID, JobID: jobID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.ReviewDecision.String == autoApplyReviewDeclined || row.SubmitUncertainAt.Valid {
		return nil
	}
	return holdForPerson(ctx, queries, userID, row.ID)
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
