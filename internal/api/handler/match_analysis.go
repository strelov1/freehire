package handler

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/candidate/fitanalysis"
	"github.com/strelov1/freehire/internal/candidate/hardconstraint"
	"github.com/strelov1/freehire/internal/candidate/jobmatch"
	"github.com/strelov1/freehire/internal/candidate/matchanalysis"
	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/candidate/resumeextract"
	"github.com/strelov1/freehire/internal/identity/userprofile"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/llm"
)

// matchHandlers serves the per-job match surfaces: the read-only skill match, the
// on-demand three-stage LLM fit analysis (GET cached / POST run / SSE stream), and the
// caller's list of analyzed jobs.
//
// The use cases (cache, staleness stamp, credit rule, coalescing) live in
// internal/candidate/fitanalysis because the autopilot and the assistant reach them with no
// fiber ctx. This handler is transport only: slug -> job, binding the caller's gateway
// credential, SSE framing, and rendering the 402 fitanalysis refuses with.
type matchHandlers struct {
	queries *db.Queries
	// userProfile loads the caller's profile (skills for the match bar, location
	// preferences for the hard-constraint blockers).
	userProfile *userprofile.Service
	// resume provides the stored-CV text and the structured résumé the analysis
	// grounds on.
	resume *resume.Store
	// matchAnalysis runs the on-demand three-stage LLM fit analysis for one
	// (candidate, job). Its client is nil when the LLM is unconfigured; Analyze then
	// degrades to a no-op. Held here to bind it per caller (fit.Analyzer wants the bound
	// one) — the unbound analyzer the service holds only answers ModelID.
	matchAnalysis *matchanalysis.Analyzer
	// llm binds the model client and the credential resolver, so an analysis is spent
	// under the account that asked for it.
	llm llmBinding
	// fit is the fit-analysis use case; it also answers the points balance, so this handler
	// holds no ledger. Nil in a fixture that exercises only the skill-match or profile paths.
	fit *fitanalysis.Service
	// bank supplies the candidate's work history. Nil when there are no queries to build it
	// over, which reads as an empty bank (and an empty bank means no analysis).
	bank candidateProfiler
	// plans answers the tailoring standing reported beside the fit one. Nil in a fixture
	// assembled without a meter.
	plans *plan.Store
}

// newMatchHandlers accepts the shared fit service used by matching and referral drafting.
func newMatchHandlers(queries *db.Queries, userProfile *userprofile.Service, resumeStore *resume.Store, analyzer *matchanalysis.Analyzer, fit *fitanalysis.Service, plans *plan.Store) *matchHandlers {
	return &matchHandlers{
		queries:       queries,
		userProfile:   userProfile,
		resume:        resumeStore,
		matchAnalysis: analyzer,
		fit:           fit,
		bank:          newCandidateProfiler(queries),
		plans:         plans,
	}
}

// meterOrNil keeps a nil *plan.Store out of the service as a non-nil interface holding a
// nil pointer, which would defeat fitanalysis's nil-meter check. Only fixtures lack a meter.
func meterOrNil(s *plan.Store) fitanalysis.Meter {
	if s == nil {
		return nil
	}
	return s
}

func (h *matchHandlers) register(api fiber.Router, mw middleware, contract fiber.Handler) {
	// Read-only per-job skill match against the caller's profile (no writes).
	api.Get("/jobs/:slug/match", mw.key, contract)
	// Ad-hoc skill match for a job posting scraped off any page (title + text),
	// no catalog job required — powers the browser extension's on-any-page card.
	api.Post("/me/match-text", mw.key, contract)
	// The on-demand LLM match analysis (GET cached / POST run through the contract, SSE stream
	// on Fiber).
	api.Get("/jobs/:slug/match-analysis", mw.key, contract)
	api.Post("/jobs/:slug/match-analysis", mw.key, mw.paidAI(plan.FeatureFit), contract)
	api.Get("/jobs/:slug/match-analysis/stream", mw.key, mw.paidAI(plan.FeatureFit), h.StreamMatchAnalysis)
	// analyses lists the jobs the caller has run the AI fit analysis on.
	api.Get("/me/tracking/analyses", mw.key, contract)
}

// callerLanguage reads the caller's preferred interface language for the fit-analysis
// prompt chain (see matchanalysis.Input.Language) and for comparing against a cached
// row's stamp. Best-effort: a lookup failure falls back to "en" rather than failing the
// request.
func (h *matchHandlers) callerLanguage(ctx context.Context, userID int64) string {
	lang, err := h.queries.GetUserLanguage(ctx, userID)
	if err != nil {
		log.Printf("matchanalysis: language for user %d: %v", userID, err)
		return "en"
	}
	return lang
}

// renderRefusal turns fitanalysis's transport-agnostic refusal into the 402 body, and
// reports whether err was one. Every fit route gates through the service, so this is the
// single place the refusal becomes a status.
func renderRefusal(c *fiber.Ctx, err error) (error, bool) {
	var refused *fitanalysis.RefusedError
	if !errors.As(err, &refused) {
		return nil, false
	}
	return refuse(c, refused.Decision), true
}

// fitRefusal is renderRefusal for the contract's two run operations: the same 402 body
// refuse writes, as the generated response.
func fitRefusal(err error) (*apigen.FitRefusal, bool) {
	var refused *fitanalysis.RefusedError
	if !errors.As(err, &refused) {
		return nil, false
	}
	d := refused.Decision
	a := viewDecision(d)
	allowance, _ := json.Marshal(a) // plain fields: cannot fail
	out := &apigen.FitRefusal{Error: refusalMessage(d.Feature, d.FairUse, planIncludes(a)), Allowance: allowance}
	if !d.FairUse && hasSomethingToBuy(d.Tier) {
		out.UpgradeURL = apigen.NewOptString(upgradePath)
	}
	return out, true
}

// liveStamps assembles what a cached analysis is judged fresh against right now. cvUploadedAt
// is passed in rather than re-read: the caller captured it up front, and a second read could
// date an analysis by a CV that replaced the one it was computed from.
func (h *matchHandlers) liveStamps(ctx context.Context, userID int64, job db.Job, cvUploadedAt *time.Time) fitanalysis.Stamps {
	return fitanalysis.Stamps{
		CVUploadedAt:   cvUploadedAt,
		JobContentHash: job.ContentHash,
		Model:          h.fit.ModelID(),
		Language:       h.callerLanguage(ctx, userID),
	}
}

// fitAnalysisResponse is the wire shape for the LLM fit analysis. HasCV is false when the
// caller has no stored CV. Stale marks a cached analysis whose CV or job changed since.
// Analysis is nil when none is cached or the LLM is unconfigured. Allowance is set on reads
// only, so the SPA can pre-block a new-job analysis that would be refused.
//
// TailorAllowance rides along because the fit and tailoring features carry separate daily
// ceilings. Our own job page no longer reads it, but it is part of the documented public API.
func fitAnalysisResponse(hasCV, stale bool, analysis *matchanalysis.Analysis, allowance, tailor *allowanceView) (*apigen.FitAnalysisResponse, error) {
	// The analysis and the allowances travel as the Go types marshal them. A nil analysis
	// is the JSON null the field always carried.
	raw, err := json.Marshal(analysis)
	if err != nil {
		return nil, err
	}
	out := &apigen.FitAnalysisResponse{Data: apigen.FitAnalysis{HasCv: hasCV, Stale: stale, Analysis: raw}}
	if allowance != nil {
		if out.Data.Allowance, err = json.Marshal(allowance); err != nil {
			return nil, err
		}
	}
	if tailor != nil {
		if out.Data.TailorAllowance, err = json.Marshal(tailor); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// GetMatchAnalysis serves the cached fit analysis for one of the caller's jobs, never calling
// the LLM. It returns the cached analysis (flagged stale when the CV or job changed
// since it was computed), or a null analysis when none is cached. Cookie or API key;
// an unknown slug is a 404. has_cv=false (no LLM ever) when no CV is stored.
func (h *matchHandlers) GetMatchAnalysis(ctx context.Context, params apigen.GetMatchAnalysisParams) (*apigen.FitAnalysisResponse, error) {
	userID, err := requireUserIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	job, err := h.queries.GetJobBySlug(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	if err := jobVisibleToCaller(job, userID, true); err != nil {
		return nil, err
	}
	cvUploadedAt, hasCV := h.cvUploadedAt(ctx, userID)
	if !hasCV {
		// No CV means no analysis is possible, so usage is moot — skip the count query.
		return fitAnalysisResponse(false, false, nil, nil, nil)
	}
	// The standings are the same either way, so they are read once.
	allowance, tailor := h.allowanceView(ctx, userID), h.tailorAllowanceView(ctx, userID)
	analysis, stored, err := h.fit.Cached(ctx, userID, job.ID)
	if err != nil {
		return nil, err
	}
	if analysis == nil {
		return fitAnalysisResponse(true, false, nil, allowance, tailor)
	}
	// Recompute the hard-constraint ceiling from the current job/résumé/dictionary and
	// apply it to the cached analysis on read — the cap is never stored, so a dictionary
	// change takes effect without marking the cache stale.
	h.capServedAnalysis(ctx, userID, job, analysis)
	stale := !h.liveStamps(ctx, userID, job, cvUploadedAt).Fresh(stored)
	return fitAnalysisResponse(true, stale, analysis, allowance, tailor)
}

// allowanceView reports where the caller stands on the fit-analysis allowance today, or nil
// when it cannot be read. Best-effort by design: the standing is shown so the SPA can
// pre-block an analysis that would be refused, and a hiccup reading it must degrade to
// "unknown" rather than fail a read that has nothing to do with metering.
func (h *matchHandlers) allowanceView(ctx context.Context, userID int64) *allowanceView {
	st := h.fit.Standing(ctx, userID)
	if st == nil {
		return nil
	}
	v := viewStanding(*st)
	return &v
}

// tailorAllowanceView reports where the caller stands on the tailoring-session allowance
// today, or nil when it cannot be read. Best-effort for the same reason as the fit one: a
// metering hiccup must cost the reader a caption, not the read.
func (h *matchHandlers) tailorAllowanceView(ctx context.Context, userID int64) *allowanceView {
	if h.plans == nil {
		return nil
	}
	st, err := h.plans.Standing(ctx, userID, plan.FeatureTailor)
	if err != nil {
		return nil
	}
	v := viewStanding(st)
	return &v
}

// PostMatchAnalysis runs the three-stage fit prompt-chain over the caller's stored CV and the
// job, caches the result per (user, job), and returns it fresh. Best-effort: an
// unconfigured or failing LLM returns has_cv with a null analysis (200) and caches
// nothing. Cookie or API key; unknown slug 404; has_cv=false when no CV is stored.
func (h *matchHandlers) RunMatchAnalysis(ctx context.Context, params apigen.RunMatchAnalysisParams) (apigen.RunMatchAnalysisRes, error) {
	ok, refusal, err := h.runMatchAnalysis(ctx, params.Slug)
	switch {
	case err != nil:
		return nil, err
	case refusal != nil:
		return refusal, nil
	}
	return ok, nil
}

// runMatchAnalysis answers either the analysis or the 402 refusal, never both.
func (h *matchHandlers) runMatchAnalysis(ctx context.Context, slug string) (*apigen.FitAnalysisResponse, *apigen.FitRefusal, error) {
	userID, err := requireUserIDFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	job, err := h.queries.GetJobBySlug(ctx, slug)
	if err != nil {
		return nil, nil, err
	}
	if err := jobVisibleToCaller(job, userID, true); err != nil {
		return nil, nil, err
	}
	cvUploadedAt, hasCV := h.cvUploadedAt(ctx, userID)
	if !hasCV {
		out, err := fitAnalysisResponse(false, false, nil, nil, nil)
		return out, nil, err
	}
	// The upload time doubles as the cache stamp, captured up front so a re-upload
	// mid-analysis cannot stamp a newer CV's time on an older CV's analysis. language is
	// captured the same way.
	language := h.callerLanguage(ctx, userID)
	// Bound before the reservation below, so a binding that refuses (a route mounted without
	// the paid gate) leaves nothing reserved behind it.
	analyzer, err := h.boundAnalyzer(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	// Take the credit before touching the LLM: the atomic debit IS the gate, so two
	// concurrent runs cannot both pass a balance only one of them could afford. A recompute
	// is free, and a run that produces nothing gives the credit back. The rule and the
	// refusal are the service's; only the status code is ours.
	reserved, err := h.fit.Reserve(ctx, userID, job.ID)
	if err != nil {
		if refusal, refused := fitRefusal(err); refused {
			return nil, refusal, nil
		}
		return nil, nil, err
	}

	// The caller's profile drives both the deterministic skills anchor and the location
	// dimension; a missing profile is tolerated (zero value → empty skills/preferences).
	profile, _ := h.userProfile.Get(ctx, userID)

	// Compute the hard-constraint blockers once: the unmet ones ground the prompt
	// (below) and the same list caps the served score (applyBlockers, after caching).
	blockers := h.jobBlockers(ctx, userID, job, profile)

	req := fitanalysis.Request{
		UserID:       userID,
		Job:          job,
		CVUploadedAt: cvUploadedAt,
		Reserved:     reserved,
		// Coalesced like the stream: a second run for the same pair while one is in flight (an
		// MCP agent asking again before the first answered, a double-click) waits for that one
		// instead of paying for a second chain.
		Claim: h.fit.Claim(userID, job.ID),
	}
	var analysis *matchanalysis.Analysis
	stale := false
	if req.Claim.IsLeader() {
		req.Analyzer = analyzer
		req.Input = h.buildAnalysisInput(ctx, job, userID, profile, blockers, language)
		analysis, err = h.fit.Run(ctx, req, nil)
	} else if analysis, err = h.fit.Follow(ctx, req); err == nil {
		// The leader analysed the CV it captured, which a re-upload since may have replaced:
		// judge the row it left as GET does, so the two answers agree.
		stale = h.followedStale(ctx, userID, job, cvUploadedAt)
	}
	if err != nil {
		// Best-effort: log (never the CV/job text) and serve no analysis.
		log.Printf("matchanalysis: analyze failed for user %d job %d: %v", userID, job.ID, err)
		out, err := fitAnalysisResponse(true, false, nil, nil, nil)
		return out, nil, err
	}
	if analysis == nil {
		// LLM unconfigured — nothing was cached.
		out, err := fitAnalysisResponse(true, false, nil, nil, nil)
		return out, nil, err
	}
	// Cache holds the uncapped LLM analysis; cap the served copy from the blockers we
	// already computed for the prompt (same recompute-on-read the GET path does).
	applyBlockers(analysis, blockers)
	out, err := fitAnalysisResponse(true, stale, analysis, nil, nil)
	return out, nil, err
}

// followedStale reports whether the row a followed leader cached is stale for this caller, by
// GET's rule. A failed read counts as stale: claiming fresh is the claim that must be earned.
func (h *matchHandlers) followedStale(ctx context.Context, userID int64, job db.Job, cvUploadedAt *time.Time) bool {
	_, stored, err := h.fit.Cached(ctx, userID, job.ID)
	if err != nil {
		return true
	}
	return !h.liveStamps(ctx, userID, job, cvUploadedAt).Fresh(stored)
}

// buildAnalysisInput assembles the fit chain's input from the candidate's profile and the
// vacancy. Split out of runAnalysis so a caller that must run the chain from a plain
// context — the autopilot's post-run refresh, which runs from the SSE writer's detached
// goroutine after the fiber ctx is gone — can build the Input once, while c is still
// valid, and carry only the plain value into that goroutine.
func (h *matchHandlers) buildAnalysisInput(ctx context.Context, job db.Job, userID int64, profile userprofile.Profile, blockers []hardconstraint.Blocker, language string) matchanalysis.Input {
	return matchanalysis.Input{
		JobTitle:            job.Title,
		JobDescription:      job.Description,
		CompanyInfo:         h.companyInfo(ctx, job.CompanySlug),
		StructuredResume:    h.candidateProfile(ctx, userID),
		Match:               jobmatch.Compute(job.Skills, profile.Skills),
		JobWorkMode:         job.WorkMode,
		JobRemote:           job.Remote,
		JobLocation:         job.Location,
		JobRegions:          job.Regions,
		JobCountries:        job.Countries,
		LocationPreferences: string(profile.LocationPreferences),
		Blockers:            blockers,
		Language:            language,
	}
}

// boundAnalyzer returns the analyzer that spends under this caller's own gateway credential.
// Binding is a network call, so a streaming caller makes it before its headers go out —
// afterwards it would stall a stream the client is already reading. It fails closed, as the
// binding does, for a context the paid-AI gate did not mark.
func (h *matchHandlers) boundAnalyzer(ctx context.Context, userID int64) (*matchanalysis.Analyzer, error) {
	caller, err := h.llm.caller(ctx, userID, llm.Feature(tagMatchAnalysis))
	if err != nil {
		return nil, err
	}
	return h.matchAnalysis.As(caller), nil
}

// autopilotAnalysis is one autopilot run's fit analysis: the cold-start fill the run's first
// tool call (cv_context) depends on, and the refresh that follows the run. Both run the same
// chain over the same Input, so it is assembled once, here.
//
// Everything it holds is a plain value because neither half runs in the request: the refresh
// fires from the SSE writer's detached goroutine, and the fill joins it there because running
// it ahead of the stream left the response silent past nginx's 60s timeout.
//
// A nil *autopilotAnalysis is a working no-op (no match surface wired).
//
// Neither half is chargeable (Reserved is false): the cold-start pre-run is unmetered by design.
type autopilotAnalysis struct {
	fit *fitanalysis.Service
	req fitanalysis.Request
}

// prepareAutopilotRun assembles the run's analysis while the fiber ctx is still valid. It
// reads — profile, blockers, language, the credential binding, the Input, the CV's upload
// stamp — and computes nothing; both halves are the caller's to run from the stream. The
// one error is the binding refusing an unmarked context, which the caller turns into a
// status before its stream opens.
func (h *matchHandlers) prepareAutopilotRun(c *fiber.Ctx, userID int64, job db.Job) (*autopilotAnalysis, error) {
	analyzer, err := h.boundAnalyzer(c.UserContext(), userID)
	if err != nil {
		return nil, err
	}
	profile, _ := h.userProfile.Get(c.Context(), userID)
	blockers := h.jobBlockers(c.Context(), userID, job, profile)
	language := h.callerLanguage(c.Context(), userID)
	cvUploadedAt, _ := h.cvUploadedAt(c.Context(), userID)
	return &autopilotAnalysis{
		fit: h.fit,
		req: fitanalysis.Request{
			UserID:       userID,
			Job:          job,
			Analyzer:     analyzer,
			Input:        h.buildAnalysisInput(c.Context(), job, userID, profile, blockers, language),
			CVUploadedAt: cvUploadedAt,
		},
	}, nil
}

// ensure fills the cache before a cold-start autopilot run, whose first tool call reads it
// and errors without one. Coalesced and never charged — the rules are
// fitanalysis.Service.Ensure's; the claim is taken here because it is per attempt, not per
// prepared run.
//
// It reports the outcome. A nil analysis (no match surface, as in fixtures) reports nothing
// missing.
func (a *autopilotAnalysis) ensure(ctx context.Context) error {
	if a == nil {
		return nil
	}
	req := a.req
	req.Claim = a.fit.Claim(req.UserID, req.Job.ID)
	return a.fit.Ensure(ctx, req)
}

// refresh recomputes the analysis after the run, unconditionally — see
// fitanalysis.Service.Refresh. It claims nothing: by the time it runs the turn is over, so
// there is no concurrent caller for this pair to coalesce with.
func (a *autopilotAnalysis) refresh(ctx context.Context) {
	if a == nil {
		return
	}
	a.fit.Refresh(ctx, a.req)
}

// cvUploadedAt reports the caller's stored-CV upload time; ok=false (no error) when CV
// storage is disabled or the caller has none stored.
func (h *matchHandlers) cvUploadedAt(ctx context.Context, userID int64) (*time.Time, bool) {
	if !h.resume.Enabled() {
		return nil, false
	}
	meta, err := h.resume.Status(ctx, userID)
	if err != nil || !meta.Present {
		return nil, false
	}
	return meta.UploadedAt, true
}

// candidateProfile returns the caller's contact-free résumé projection for the fit input, or
// the zero value when the caller has none current (no résumé, unconfigured LLM, not yet
// extracted, or stale) — the fit chain then produces no analysis (the raw CV is never sent as
// a fallback). Best-effort: a read error degrades to the zero value.
func (h *matchHandlers) candidateProfile(ctx context.Context, userID int64) resumeextract.Professional {
	return candidateProfileFrom(ctx, h.resume, h.candidateBank(), userID)
}

// candidateProfileFrom composes the contact-free projection the model-facing surfaces read:
// the experience bank, layered over what the structured résumé still owns (education,
// languages, the summary, the years estimate).
//
// It takes a context.Context rather than a *fiber.Ctx because the assistant's
// cover_letter_draft tool calls it from a detached SSE-writer goroutine with no request.
func candidateProfileFrom(ctx context.Context, resumeStore *resume.Store, bank candidateProfiler, userID int64) resumeextract.Professional {
	// The structured résumé still owns education, languages, the summary and the years
	// estimate; read best-effort, a stale or absent structure costs those sections only.
	var st resumeextract.Structured
	if resumeStore != nil && resumeStore.Enabled() {
		if stored, ok, err := resumeStore.Structured(ctx, userID); err == nil && ok {
			st = stored
		}
	}
	if bank == nil {
		return resumeextract.Professional{}
	}
	profile, err := bank.Professional(ctx, userID, st)
	if err != nil {
		log.Printf("candidate profile: user %d: %v", userID, err)
		return resumeextract.Professional{}
	}
	// Returned as-is, empty work history included: the chain refuses a candidate with no
	// experience. No fallback to the structure's own history, since scoring against experience
	// nothing owns is worse than not scoring, and it would hide a failed backfill.
	return profile
}

// candidateBank returns the bank the fit chain reads, building it from the handler's
// queries when the field was not wired. A nil field must not be read as "this candidate
// has no experience": those are different statements, and collapsing them would deny
// someone their fit analysis over an assembly detail.
func (h *matchHandlers) candidateBank() candidateProfiler {
	if h.bank != nil {
		return h.bank
	}
	if h.queries == nil {
		return nil
	}
	return experience.NewStore(experience.NewQueriesRepository(h.queries))
}

// candidateProfiler is the one operation the fit chain needs from the experience bank.
type candidateProfiler interface {
	Professional(ctx context.Context, userID int64, st resumeextract.Structured) (resumeextract.Professional, error)
}

// newCandidateProfiler builds the bank the fit chain reads, or nil when there are no
// queries to build it over.
func newCandidateProfiler(queries *db.Queries) candidateProfiler {
	if queries == nil {
		return nil
	}
	return experience.NewStore(experience.NewQueriesRepository(queries))
}

// companyInfo returns the raw company_info JSON for the job's company, or "" when the
// company is unknown or has none — the analysis then grounds on the job text alone.
func (h *matchHandlers) companyInfo(ctx context.Context, companySlug string) string {
	if companySlug == "" {
		return ""
	}
	company, err := h.queries.GetCompany(ctx, companySlug)
	if err != nil {
		return ""
	}
	return string(company.CompanyInfo)
}
