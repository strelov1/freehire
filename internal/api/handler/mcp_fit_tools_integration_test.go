//go:build integration

// The fit-analysis and ATS tools of the signed-in MCP server run the REST routes' own handlers
// behind the paid gate those routes sit behind: a free account is refused before any model
// call, a run caches what the cached read then serves, a fresh analysis is not paid for twice,
// a run that outlasts the wait answers "running" and lands in the cache anyway, and a run that
// follows it says when the vacancy changed meanwhile.
package handler

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tmc/langchaingo/llms"

	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/candidate/atscheck"
	"github.com/strelov1/freehire/internal/candidate/fitanalysis"
	"github.com/strelov1/freehire/internal/candidate/matchanalysis"
	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/candidate/resumeextract"
	"github.com/strelov1/freehire/internal/identity/userprofile"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/llm"
)

// mcpFitFixture is a free account with a stored, structured CV and a banked career, the
// handlers behind the fit and ATS routes over model, and an MCP session as that account.
func mcpFitFixture(t *testing.T, pool *pgxpool.Pool, email string, model llms.Model) (*mcpToolCaller, int64) {
	t.Helper()
	ctx := context.Background()
	queries := db.New(pool)
	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ($1) RETURNING id`, email).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	store := resume.New(newFakeResumeBlobs(), &fakeResumeRepo{})
	if _, err := store.Put(ctx, userID, "text/plain", []byte("Backend engineer.\nSkills\nGolang, Kafka")); err != nil {
		t.Fatalf("seed CV: %v", err)
	}
	if err := store.SetStructured(ctx, userID, resumeextract.Structured{Summary: "Backend engineer.", Skills: []string{"Go"}}, "test-model", resumeUploadedAt); err != nil {
		t.Fatalf("seed structured: %v", err)
	}
	seedBankedCareer(t, queries, userID)

	plans := plan.NewStore(queries, pool, plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureFit, fitProDailyForTests))
	an := matchanalysis.NewAnalyzer(llm.NewWithModel(model))
	h := &assistantHandlers{
		plans: plans,
		matchH: &matchHandlers{
			queries: queries, userProfile: userprofile.New(ownedProfile()), resume: store,
			matchAnalysis: an, fit: fitanalysis.New(queries, plans, an),
		},
		resume: &resumeHandlers{
			userProfile: userprofile.New(ownedProfile()), facets: atsFacets(), resume: store,
			atsAnalyzer: atscheck.NewAnalyzer(nil), atsCache: queries,
		},
	}
	return newMCPToolCaller(t, h, userID), userID
}

func TestMCPFitTools_RunBehindThePaidGateAndCache(t *testing.T) {
	pool := startPostgres(t)
	model := &fitModel{resp: []string{fitStage1, fitStage2, fitStage3}}
	mcpc, user := mcpFitFixture(t, pool, "mcp-fit@example.test", model)
	seedCoordinatorJob(t, pool, "mcpfit", 0)
	slug := coordinatorJobSlug("mcpfit", 0)
	args := map[string]any{"job_slug": slug}

	// A free account is refused before any model call: hosted MCP is no way around paying.
	for _, name := range []string{"fit_analysis_run", "ats_review"} {
		in := args
		if name == "ats_review" {
			in = nil
		}
		if text, failed := mcpc.call(name, in); !failed || !strings.Contains(text, "paid plan") {
			t.Fatalf("free %s = %q (failed %v), want the paid-plan refusal", name, text, failed)
		}
	}
	if model.n != 0 {
		t.Fatalf("free run reached the model %d times", model.n)
	}
	// Reading costs nothing and needs no plan.
	if text, failed := mcpc.call("fit_analysis_get", args); failed || !strings.Contains(text, `"analysis":null`) {
		t.Fatalf("fit_analysis_get before a run = %q (failed %v), want a null analysis", text, failed)
	}
	if text, failed := mcpc.call("ats_report", nil); failed || !strings.Contains(text, `"has_cv":true`) {
		t.Fatalf("free ats_report = %q (failed %v)", text, failed)
	}

	makePro(t, pool, user)
	run := mcpc.ok("fit_analysis_run", args)
	fit, _ := run["fit"].(map[string]any)
	if run["status"] != "done" || fit["analysis"] == nil {
		t.Fatalf("pro fit_analysis_run = %v, want a finished analysis", run)
	}
	if model.n != 3 {
		t.Fatalf("one run made %d model calls, want the 3 stages", model.n)
	}
	// A fresh cached analysis is answered as is: no second chain.
	if again := mcpc.ok("fit_analysis_run", args); again["status"] != "done" || model.n != 3 {
		t.Fatalf("repeat run = %v after %d model calls, want the cached analysis and none", again, model.n)
	}
	got := mcpc.ok("fit_analysis_get", args)
	if got["analysis"] == nil || got["stale"] != false {
		t.Fatalf("fit_analysis_get after a run = %v, want the fresh analysis", got)
	}
	if text, failed := mcpc.call("fit_analysis_run", map[string]any{"job_slug": "no-such-job"}); !failed || !strings.Contains(text, "no-such-job") {
		t.Fatalf("run of an unknown vacancy = %q (failed %v)", text, failed)
	}
	if review := mcpc.ok("ats_review", nil); review["has_cv"] != true {
		t.Fatalf("pro ats_review = %v, want the report", review)
	}
}

func TestMCPFitTools_ASlowRunAnswersRunningAndLandsInTheCache(t *testing.T) {
	saved := fitToolWait
	fitToolWait = 50 * time.Millisecond
	t.Cleanup(func() { fitToolWait = saved })

	pool := startPostgres(t)
	model := newBlockingFitModel()
	mcpc, user := mcpFitFixture(t, pool, "mcp-fit-slow@example.test", model)
	makePro(t, pool, user)
	seedCoordinatorJob(t, pool, "mcpslow", 0)
	args := map[string]any{"job_slug": coordinatorJobSlug("mcpslow", 0)}

	if run := mcpc.ok("fit_analysis_run", args); run["status"] != "running" {
		t.Fatalf("slow run = %v, want status running", run)
	}
	<-model.started
	// The vacancy is re-crawled mid-run, so the analysis in flight is of its older text.
	if _, err := pool.Exec(context.Background(), `UPDATE jobs SET content_hash = 'recrawled' WHERE public_slug = $1`, args["job_slug"]); err != nil {
		t.Fatalf("change the job: %v", err)
	}
	// Asked again mid-run, it follows the run in flight rather than starting a second chain,
	// and says the analysis it was handed is of a vacancy text since replaced.
	fitToolWait = 10 * time.Second
	second := make(chan map[string]any, 1)
	go func() { second <- mcpc.ok("fit_analysis_run", args) }()
	time.Sleep(100 * time.Millisecond) // let the second call reach the claim before the leader finishes
	close(model.release)
	run := <-second
	fit, _ := run["fit"].(map[string]any)
	if run["status"] != "done" || fit["analysis"] == nil || fit["stale"] != true {
		t.Fatalf("followed run after a re-upload = %v, want the leader's analysis flagged stale", run)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		if got := mcpc.ok("fit_analysis_get", args); got["analysis"] != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the detached run never cached its analysis")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if model.n != 3 {
		t.Fatalf("model calls = %d, want one chain of 3", model.n)
	}
}
