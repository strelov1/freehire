package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/observability"
)

// The fit-analysis and CV-feedback tools of the signed-in MCP server: what GET/POST
// /jobs/:slug/match-analysis and GET/POST /me/profile/ats-report serve a keyed caller. Each
// runs the route's own contract handler under auth.AgentContext, and a tool that calls a model
// first passes the paid-AI gate its route sits behind (requirePaidAI). Served to grants and
// full-scope keys alike, as the routes are.
//
// /me/cvs/:id/job-match and /ats-delta stay out on purpose: they are cookie-only so a tailoring
// agent cannot read the score of the CV it is editing.

// fitToolWait is how long fit_analysis_run holds the call open before answering "running".
// The chain is three model calls: the middle one took 45-83s when measured and the audit is
// allowed twice that (matchanalysis' timeoutForStage), so a whole run often outlasts the ~60s
// many MCP clients give a tool call. Past this bound the run carries on detached, caches its
// result, and the cached read returns it. A variable so a test can shorten it.
var fitToolWait = 45 * time.Second

// fitRunResult is fit_analysis_run's answer. Fit is the analysis as the cached read serves it,
// set when Status is "done".
type fitRunResult struct {
	Status  string          `json:"status"`
	Fit     json.RawMessage `json:"fit,omitempty"`
	Message string          `json:"message,omitempty"`
}

// fitOutcome is one detached run's answer: the analysis or the refusal, or an error.
type fitOutcome struct {
	ok      *apigen.FitAnalysisResponse
	refusal *apigen.FitRefusal
	err     error
}

func (h *assistantHandlers) fitMCPTools() []assistant.Tool {
	slugArg := func(raw json.RawMessage) (string, error) {
		var in struct {
			JobSlug string `json:"job_slug"`
		}
		if err := assistant.DecodeArgs(raw, &in); err != nil {
			return "", err
		}
		slug := strings.TrimSpace(in.JobSlug)
		return slug, requireSlug("job_slug", slug)
	}
	return []assistant.Tool{
		{
			Name: "fit_analysis_get", Title: "Read my fit analysis for a vacancy", Effect: assistant.EffectReads, Idempotent: true,
			Description: "The cached AI fit analysis of the candidate against one vacancy, never calling a model: " +
				"has_cv (false when the account has no CV on the site), analysis (overall score, verdict, per-dimension " +
				"scores, requirement-by-requirement match, strengths, gaps and a recommendation; null when none is " +
				"cached yet), stale (the CV or the vacancy changed since it was computed) and today's fit allowance. " +
				"An analysis still being computed appears here once it finishes.",
			Schema: objectSchema(map[string]any{"job_slug": vacancySlugProperty}, "job_slug"),
			Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
				slug, err := slugArg(raw)
				if err != nil {
					return nil, err
				}
				if h.matchH == nil {
					return nil, fiber.NewError(fiber.StatusServiceUnavailable, "fit analysis is not available")
				}
				resp, err := h.matchH.GetMatchAnalysis(auth.AgentContext(ctx, userID), apigen.GetMatchAnalysisParams{Slug: slug})
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, jobNotFound(slug)
				}
				return okData(resp, err)
			},
		},
		{
			Name: "fit_analysis_run", Title: "Run the AI fit analysis for a vacancy", Effect: assistant.EffectAdds, Idempotent: true,
			Description: "Runs the AI fit analysis of the candidate's CV and experience against one vacancy and caches " +
				"it. A fresh cached analysis is returned as is, calling no model. Needs a paid plan; a vacancy not " +
				"analysed before uses one fit analysis from today's allowance (402 when none is left), a recompute is " +
				"free. Returns status \"done\" with fit (has_cv, stale, analysis), or status \"running\" when the " +
				"analysis takes longer than about 45 seconds: it carries on and its result is cached for the vacancy " +
				"within a few minutes. A null analysis when done means none could be produced.",
			Schema: objectSchema(map[string]any{"job_slug": vacancySlugProperty}, "job_slug"),
			Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
				slug, err := slugArg(raw)
				if err != nil {
					return nil, err
				}
				if h.matchH == nil {
					return nil, fiber.NewError(fiber.StatusServiceUnavailable, "fit analysis is not available")
				}
				// The gate POST /jobs/:slug/match-analysis sits behind, so this door is not a way around paying.
				if err := requirePaidAI(ctx, entitlementOf(h.plans), userID, plan.FeatureFit); err != nil {
					return nil, err
				}
				return h.runFitTool(ctx, userID, slug)
			},
		},
		{
			Name: "ats_report", Title: "Read my CV's ATS report", Effect: assistant.EffectReads, Idempotent: true,
			Description: "The ATS-readiness report of the CV stored on the site, calling no model: an overall score " +
				"and its potential, category scores with their checks, the role's keywords the CV already has " +
				"(strong_keywords) and the ones it lacks (recommended_keywords), scored against the profile's selected " +
				"specializations. reviewed is true when an AI review is folded in. has_cv is false, and report null, " +
				"when no CV is stored.",
			Schema: assistant.ClosedEmptySchema,
			Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
				if err := assistant.DecodeArgs(raw, &struct{}{}); err != nil {
					return nil, err
				}
				if h.resume == nil {
					return nil, fiber.NewError(fiber.StatusServiceUnavailable, "the ATS report is not available")
				}
				resp, err := h.resume.GetAtsReport(auth.AgentContext(ctx, userID))
				if err != nil {
					return nil, contractToolError(err)
				}
				return json.RawMessage(resp.Data), nil
			},
		},
		{
			Name: "ats_review", Title: "Run the AI review of my CV", Effect: assistant.EffectOverwrites,
			Description: "Runs the AI review of the CV stored on the site (structure, wording, impact, as a recruiter " +
				"and an ATS read it), caches it in place of any earlier review, and returns the ATS report with it " +
				"folded in (reviewed: true). Needs a paid plan (402 otherwise); it draws on no daily allowance. When no " +
				"review can be produced the report comes back without one.",
			Schema: assistant.ClosedEmptySchema,
			Run: func(ctx context.Context, userID int64, raw json.RawMessage) (any, error) {
				if err := assistant.DecodeArgs(raw, &struct{}{}); err != nil {
					return nil, err
				}
				if h.resume == nil {
					return nil, fiber.NewError(fiber.StatusServiceUnavailable, "the ATS report is not available")
				}
				// The gate POST /me/profile/ats-report sits behind.
				if err := requirePaidAI(ctx, entitlementOf(h.plans), userID, unmeteredAI); err != nil {
					return nil, err
				}
				resp, err := h.resume.PostAtsReport(plan.WithPaidAI(auth.AgentContext(ctx, userID)))
				if err != nil {
					return nil, contractToolError(err)
				}
				return json.RawMessage(resp.Data), nil
			},
		},
	}
}

// runFitTool answers a fresh cached analysis as is, and otherwise runs POST's own use case
// (runMatchAnalysis) on a detached context, waiting up to fitToolWait for it. The allowance is
// reserved before any model call, normally in milliseconds, so a 402 reaches the agent on this
// call. Only if that reservation itself outlasts the wait does the agent see "running" and meet
// the 402 on its next run.
//
// The run is detached because the call may end first: the allowance is already spent by then,
// so, as with the stream, finishing caches the analysis for the next read. A second run for
// the same vacancy while this one is in flight follows it (runMatchAnalysis claims the pair)
// rather than paying for another chain.
func (h *assistantHandlers) runFitTool(ctx context.Context, userID int64, slug string) (any, error) {
	agent := auth.AgentContext(ctx, userID)
	cached, err := h.matchH.GetMatchAnalysis(agent, apigen.GetMatchAnalysisParams{Slug: slug})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, jobNotFound(slug)
	}
	if err != nil {
		return nil, contractToolError(err)
	}
	if d := cached.Data; !d.HasCv || (!d.Stale && hasAnalysis(d.Analysis)) {
		return fitDone(cached)
	}

	done := make(chan fitOutcome, 1)
	run := plan.WithPaidAI(context.WithoutCancel(agent))
	go func() {
		// No recover middleware covers this goroutine; a panic would take the process down.
		defer func() {
			if r := recover(); r != nil {
				err := fmt.Errorf("fit_analysis_run: panic: %v", r)
				observability.CaptureError(context.Background(), err)
				done <- fitOutcome{err: err}
			}
		}()
		ok, refusal, err := h.matchH.runMatchAnalysis(run, slug)
		done <- fitOutcome{ok: ok, refusal: refusal, err: err}
	}()

	wait := time.NewTimer(fitToolWait)
	defer wait.Stop()
	select {
	case o := <-done:
		switch {
		case errors.Is(o.err, pgx.ErrNoRows):
			return nil, jobNotFound(slug)
		case o.err != nil:
			return nil, contractToolError(o.err)
		case o.refusal != nil:
			return nil, assistant.WithLogReason(fiber.NewError(fiber.StatusPaymentRequired, o.refusal.Error), "fit allowance spent")
		}
		return fitDone(o.ok)
	case <-wait.C:
		log.Printf("fit_analysis_run: user %d still running after %s, answering running", userID, fitToolWait)
		return fitRunResult{
			Status:  "running",
			Message: "The analysis is still running. It is cached for this vacancy when it finishes, usually within a few minutes.",
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fitDone is a finished analysis as fit_analysis_run answers it.
func fitDone(resp *apigen.FitAnalysisResponse) (any, error) {
	data, err := okData(resp, nil)
	if err != nil {
		return nil, err
	}
	return fitRunResult{Status: "done", Fit: data.(json.RawMessage)}, nil
}

// hasAnalysis reports whether a marshalled analysis is one rather than JSON null.
func hasAnalysis(raw []byte) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null"
}
