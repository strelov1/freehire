//go:build integration

// Integration tests for auto-apply over the signed-in MCP server and its HTTP parity routes
// (openspec/changes/auto-apply-over-mcp): the account switch, the full start → review →
// block → answer → retry → cancel flow through real tool calls, and the uncertain-submission
// refusal.
package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/candidate/answerbank"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/ingest/screeninganswers"
	"github.com/strelov1/freehire/internal/platform/db"
)

// mcpToolCaller runs the account server's tools for one user over in-memory transports.
type mcpToolCaller struct {
	t       *testing.T
	session *mcp.ClientSession
}

func newMCPToolCaller(t *testing.T, h *assistantHandlers, userID int64) *mcpToolCaller {
	t.Helper()
	session := connectMCPTools(t, mcpAccountTools(h, testMCPOrigin), strconv.FormatInt(userID, 10))
	return &mcpToolCaller{t: t, session: session}
}

// call runs a tool and returns its text and whether it failed.
func (c *mcpToolCaller) call(name string, args map[string]any) (string, bool) {
	c.t.Helper()
	res, err := c.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		c.t.Fatalf("%s: %v", name, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

// ok runs a tool that must succeed and decodes its result.
func (c *mcpToolCaller) ok(name string, args map[string]any) map[string]any {
	c.t.Helper()
	text, failed := c.call(name, args)
	if failed {
		c.t.Fatalf("%s failed: %s", name, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		c.t.Fatalf("%s: decode %s: %v", name, text, err)
	}
	return out
}

func historyEvents(view map[string]any) []string {
	var out []string
	for _, e := range view["history"].([]any) {
		out = append(out, e.(map[string]any)["event"].(string))
	}
	return out
}

func newAutoApplyMCPFixture(t *testing.T) (*pgxpool.Pool, *assistantHandlers, *db.Queries, int64, int64) {
	t.Helper()
	pool := startPostgres(t)
	truncateAutoApplyEnqueueTables(t, pool)
	iss := auth.NewIssuer("test-secret", time.Hour)
	_, h, _ := newAutoApplyTailorAppFull(pool, iss, &turnModel{}, plan.DefaultConfig(), "")
	queries := db.New(pool)
	h.answerBank = answerbank.NewStore(answerbank.NewQueriesRepository(queries))
	h.pool = pool
	h.screeningAnswers = screeninganswers.New(screeninganswers.NewQueriesRepository(queries, pool))

	userID, _ := autoApplyTailorUser(t, pool, iss, "mcp-auto-apply@example.test")
	insertBaseCV(t, pool, userID)
	jobID := insertAutoApplyJob(t, pool, "mcp-gh-job")
	return pool, h, queries, userID, jobID
}

func TestAutoApplyOverMCP_FullFlow(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	mcpc := newMCPToolCaller(t, h, userID)
	slug := map[string]any{"job_slug": "mcp-gh-job"}

	// The switch is off by default: acting is refused, reading is not.
	if text, failed := mcpc.call("auto_apply_start", slug); !failed || !strings.Contains(text, "turned off") {
		t.Fatalf("start with the switch off = %q failed=%v, want the switch refusal", text, failed)
	}
	mcpc.ok("auto_apply_list", map[string]any{})

	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}
	if got := mcpc.ok("auto_apply_start", slug)["status"]; got != "tailoring" {
		t.Fatalf("status after start = %v, want tailoring", got)
	}

	// The worker tailors and previews; one question has no answer yet.
	entry, err := queries.GetAutoApplyQueueEntryForJob(ctx, db.GetAutoApplyQueueEntryForJobParams{UserID: userID, JobID: jobID})
	if err != nil {
		t.Fatal(err)
	}
	var cv uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO cvs (user_id, title, data) VALUES ($1, 'Tailored', '{}') RETURNING id`, userID).Scan(&cv); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.SetAutoApplyTailoredCV(ctx, db.SetAutoApplyTailoredCVParams{ID: entry.ID, TailoredCvID: &cv}); err != nil {
		t.Fatal(err)
	}
	preview := []byte(`{"fields":[{"label":"Email","value":"a@b.c"}],"pending":[{"label":"Why us?","will_draft_at_submission":false},{"label":"Cover letter","will_draft_at_submission":true}]}`)
	if _, err := queries.SetAutoApplyResolvedPreview(ctx, db.SetAutoApplyResolvedPreviewParams{ID: entry.ID, ResolvedPreview: preview}); err != nil {
		t.Fatal(err)
	}
	view := mcpc.ok("auto_apply_get", slug)
	if view["status"] != "pending_review" || !strings.Contains(jsonText(t, view["pending_answers"]), "Why us?") {
		t.Fatalf("view = %v, want pending_review listing the pending question", view)
	}
	// A question the submission drafts from the CV is not put to the person.
	if strings.Contains(jsonText(t, view["pending_answers"]), "Cover letter") ||
		!strings.Contains(jsonText(t, view["drafted_at_submission"]), "Cover letter") {
		t.Fatalf("view = %v, want the drafted question listed apart from pending_answers", view)
	}

	// The agent relays the person's answer; it is theirs, so it is sendable.
	mcpc.ok("answer_bank_save", map[string]any{"question": "Why us?", "answer": "I like the product."})
	sendable, err := h.answerBank.Sendable(ctx, userID)
	if err != nil || len(sendable) != 1 {
		t.Fatalf("sendable = %v err=%v, want the saved answer", sendable, err)
	}

	// Refresh drops the stale preview for the preview pass to recompute.
	if got := mcpc.ok("auto_apply_retry", slug)["status"]; got != "tailoring" {
		t.Fatalf("status after refresh = %v, want tailoring (preview dropped)", got)
	}
	// Nothing is left to ask, yet an attempt an agent started is never approved on its own:
	// it waits for the person, who reviews it on freehire.
	if _, err := queries.SetAutoApplyResolvedPreview(ctx, db.SetAutoApplyResolvedPreviewParams{ID: entry.ID, ResolvedPreview: []byte(`{"fields":[]}`), NoQuestions: true}); err != nil {
		t.Fatal(err)
	}
	view = mcpc.ok("auto_apply_get", slug)
	if view["status"] != "pending_review" || view["review_url"] != testMCPOrigin+"/my/tracking/mcp-gh-job?tab=auto_apply" {
		t.Fatalf("view = %v, want pending_review with the person's review link", view)
	}
	// No tool lets the agent approve it.
	tools, err := mcpc.session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "auto_apply_review" {
			t.Fatal("auto_apply_review is served: an agent could approve an application")
		}
	}
	personApproves(t, h, queries, userID, jobID)
	if got := mcpc.ok("auto_apply_get", slug)["status"]; got != "approved" {
		t.Fatalf("status after the person's approval = %v, want approved", got)
	}

	// The submission parks on a question; answering and retrying re-arms it.
	unmapped := []byte(`[{"id":"q2","label":"Start date?","required":true,"reason":"no known answer"}]`)
	if err := queries.MarkAutoApplyBlocked(ctx, db.MarkAutoApplyBlockedParams{ID: entry.ID, LastError: "internal", Unmapped: unmapped}); err != nil {
		t.Fatal(err)
	}
	view = mcpc.ok("auto_apply_get", slug)
	if view["status"] != "blocked" || !strings.Contains(jsonText(t, view["open_questions"]), "Start date?") {
		t.Fatalf("view = %v, want blocked with the open question", view)
	}
	if strings.Contains(jsonText(t, view), "internal") {
		t.Errorf("the view leaks last_error: %v", view)
	}
	// The agent's retry sends it back to the person: what it answered is not sent unseen.
	if got := mcpc.ok("auto_apply_retry", slug)["status"]; got != "tailoring" {
		t.Fatalf("status after retry = %v, want tailoring (approval and preview dropped)", got)
	}
	// It starts a new review, so the person is notified again.
	var cycle int64
	if err := pool.QueryRow(ctx, `SELECT review_cycle FROM auto_apply_queue WHERE id = $1`, entry.ID).Scan(&cycle); err != nil || cycle != 1 {
		t.Fatalf("review_cycle after the agent's retry = %d err=%v, want 1", cycle, err)
	}
	// An approval from a page loaded before the retry approves nothing: there is no preview yet.
	if err := tryPersonApproval(h, queries, userID, jobID); err == nil {
		t.Fatal("an approval landed while the preview was being recomputed")
	}
	if got := mcpc.ok("auto_apply_get", slug)["status"]; got != "tailoring" {
		t.Fatalf("status after a stale approval = %v, want tailoring", got)
	}
	if _, err := queries.SetAutoApplyResolvedPreview(ctx, db.SetAutoApplyResolvedPreviewParams{ID: entry.ID, ResolvedPreview: []byte(`{"fields":[]}`), NoQuestions: true}); err != nil {
		t.Fatal(err)
	}
	if got := mcpc.ok("auto_apply_get", slug)["status"]; got != "pending_review" {
		t.Fatalf("status after the retried preview = %v, want pending_review", got)
	}

	list := mcpc.ok("auto_apply_list", map[string]any{})
	if !strings.Contains(jsonText(t, list), "mcp-gh-job") {
		t.Fatalf("list = %v, want the attempt", list)
	}

	mcpc.ok("auto_apply_cancel", slug)
	view = mcpc.ok("auto_apply_get", slug)
	want := []string{"queued", "tailored", "ready_for_review", "retried", "ready_for_review", "approved", "blocked", "retried", "ready_for_review", "cancelled"}
	if view["status"] != "cancelled" || strings.Join(historyEvents(view), ",") != strings.Join(want, ",") {
		t.Fatalf("after cancel status=%v history=%v, want cancelled with %v", view["status"], historyEvents(view), want)
	}
}

// personApproves records the person's approval the way the tracking page's review does.
func personApproves(t *testing.T, h *assistantHandlers, queries *db.Queries, userID, jobID int64) {
	t.Helper()
	if err := tryPersonApproval(h, queries, userID, jobID); err != nil {
		t.Fatal(err)
	}
}

func tryPersonApproval(h *assistantHandlers, queries *db.Queries, userID, jobID int64) error {
	row, err := queries.GetAutoApplyQueueEntryForJob(context.Background(), db.GetAutoApplyQueueEntryForJobParams{UserID: userID, JobID: jobID})
	if err != nil {
		return err
	}
	entry := autoApplyEntry{ID: row.ID, UserID: userID, JobID: jobID, TailoredCvID: row.TailoredCvID, ReviewDecision: row.ReviewDecision}
	return h.decideAutoApplyReview(context.Background(), entry, autoApplyReviewApproved)
}

// An API key driving an apply session is an agent too: it is handed the person's review link.
func TestAutoApplyApplySession_AgentGetsTheReviewURL(t *testing.T) {
	pool, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	h.origin = testMCPOrigin
	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}
	mcpc := newMCPToolCaller(t, h, userID)
	mcpc.ok("auto_apply_start", map[string]any{"job_slug": "mcp-gh-job"})
	entry, err := queries.GetAutoApplyQueueEntryForJob(ctx, db.GetAutoApplyQueueEntryForJobParams{UserID: userID, JobID: jobID})
	if err != nil {
		t.Fatal(err)
	}
	var cv uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO cvs (user_id, title, data) VALUES ($1, 'Tailored', '{}') RETURNING id`, userID).Scan(&cv); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.SetAutoApplyTailoredCV(ctx, db.SetAutoApplyTailoredCVParams{ID: entry.ID, TailoredCvID: &cv}); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.SetAutoApplyResolvedPreview(ctx, db.SetAutoApplyResolvedPreviewParams{ID: entry.ID, ResolvedPreview: []byte(`{"fields":[]}`), NoQuestions: true}); err != nil {
		t.Fatal(err)
	}

	var get assistant.Tool
	for _, tool := range h.assistantApplyTools(jobID) {
		if tool.Name == "auto_apply_get" {
			get = tool
		}
	}
	out, err := get.Run(ctx, userID, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	view := out.(autoApplyAttemptView)
	if view.Status != "pending_review" || view.ReviewURL != testMCPOrigin+"/my/tracking/mcp-gh-job?tab=auto_apply" {
		t.Fatalf("apply-session view for an agent = %+v, want pending_review with the review link", view)
	}
}

func TestAutoApplyOverMCP_UncertainSubmissionIsNeverRetried(t *testing.T) {
	_, h, queries, userID, jobID := newAutoApplyMCPFixture(t)
	ctx := context.Background()
	if err := queries.SetAgentsMayApply(ctx, db.SetAgentsMayApplyParams{ID: userID, AgentsMayApply: true}); err != nil {
		t.Fatal(err)
	}
	mcpc := newMCPToolCaller(t, h, userID)
	slug := map[string]any{"job_slug": "mcp-gh-job"}
	mcpc.ok("auto_apply_start", slug)
	entry, err := queries.GetAutoApplyQueueEntryForJob(ctx, db.GetAutoApplyQueueEntryForJobParams{UserID: userID, JobID: jobID})
	if err != nil {
		t.Fatal(err)
	}
	if err := queries.MarkAutoApplySubmitUncertain(ctx, db.MarkAutoApplySubmitUncertainParams{ID: entry.ID, LastError: "unconfirmed"}); err != nil {
		t.Fatal(err)
	}

	view := mcpc.ok("auto_apply_get", slug)
	if view["status"] != "failed" || view["may_have_reached_employer"] != true {
		t.Fatalf("view = %v, want failed and may_have_reached_employer", view)
	}
	for _, tool := range []string{"auto_apply_retry", "auto_apply_cancel"} {
		if text, failed := mcpc.call(tool, slug); !failed || !strings.Contains(text, "may already have reached the employer") {
			t.Fatalf("%s = %q failed=%v, want the uncertain refusal", tool, text, failed)
		}
	}
}

func TestAgentPermissions_OnlyTheBrowserMayTurnItOn(t *testing.T) {
	pool := startPostgres(t)
	truncateAutoApplyEnqueueTables(t, pool)
	iss := auth.NewIssuer("test-secret", time.Hour)
	_, _, mw := newAutoApplyTailorAppFull(pool, iss, &turnModel{}, plan.DefaultConfig(), "")
	queries := db.New(pool)
	userID, cookie := autoApplyTailorUser(t, pool, iss, "perm@example.test")

	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	perms := &agentPermissionHandlers{queries: queries}
	perms.register(app.Group("/api/v1"), mw, newContract(contractHandlers{agentPermissionHandlers: perms}))

	put := func(withCookie bool, bearer string) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/me/agent-permissions",
			strings.NewReader(`{"agents_may_apply":true}`))
		req.Header.Set("Content-Type", "application/json")
		if withCookie {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	if got := put(false, "fhk_whatever"); got != fiber.StatusUnauthorized {
		t.Fatalf("PUT with an API key = %d, want 401", got)
	}
	if got := put(true, ""); got != fiber.StatusOK {
		t.Fatalf("PUT with the cookie = %d, want 200", got)
	}
	if allowed, err := queries.GetAgentsMayApply(context.Background(), userID); err != nil || !allowed {
		t.Fatalf("agents_may_apply = %v err=%v, want true", allowed, err)
	}
}

func TestJobAutoApplyRetryAndCancelRoutes(t *testing.T) {
	pool := startPostgres(t)
	truncateAutoApplyEnqueueTables(t, pool)
	iss := auth.NewIssuer("test-secret", time.Hour)
	_, h, mw := newAutoApplyTailorAppFull(pool, iss, &turnModel{}, plan.DefaultConfig(), "")
	queries := db.New(pool)
	userID, cookie := autoApplyTailorUser(t, pool, iss, "routes@example.test")
	jobID := insertAutoApplyJob(t, pool, "routes-job")
	queueID := insertAutoApplyQueueRow(t, pool, userID, jobID)

	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	api := app.Group("/api/v1")
	api.Post("/jobs/:slug/auto-apply/retry", mw.cookie, newContract(contractHandlers{assistantHandlers: h}))
	api.Delete("/jobs/:slug/auto-apply", mw.cookie, newContract(contractHandlers{assistantHandlers: h}))
	do := func(method, path string) int {
		req := httptest.NewRequestWithContext(context.Background(), method, path, nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	if got := do(http.MethodPost, "/api/v1/jobs/routes-job/auto-apply/retry"); got != fiber.StatusConflict {
		t.Fatalf("retry of a healthy attempt = %d, want 409", got)
	}
	if err := queries.MarkAutoApplyBlocked(context.Background(), db.MarkAutoApplyBlockedParams{ID: queueID, LastError: "p", Unmapped: []byte("[]")}); err != nil {
		t.Fatal(err)
	}
	if got := do(http.MethodPost, "/api/v1/jobs/routes-job/auto-apply/retry"); got != fiber.StatusOK {
		t.Fatalf("retry of a blocked attempt = %d, want 200", got)
	}
	if got := do(http.MethodDelete, "/api/v1/jobs/routes-job/auto-apply"); got != fiber.StatusOK {
		t.Fatalf("cancel = %d, want 200", got)
	}
	if got := do(http.MethodDelete, "/api/v1/jobs/routes-job/auto-apply"); got != fiber.StatusNotFound {
		t.Fatalf("cancel with no attempt = %d, want 404", got)
	}
}

func jsonText(t *testing.T, v any) string { return string(mustJSON(t, v)) }

// Whether attempts go out without a review is the person's call: an API key may read the
// switch but not set it.
func TestAutoApplySettings_OnlyTheBrowserMaySetIt(t *testing.T) {
	pool := startPostgres(t)
	truncateAutoApplyEnqueueTables(t, pool)
	iss := auth.NewIssuer("test-secret", time.Hour)
	_, _, mw := newAutoApplyTailorAppFull(pool, iss, &turnModel{}, plan.DefaultConfig(), "")
	queries := db.New(pool)
	userID, cookie := autoApplyTailorUser(t, pool, iss, "confirm-each@example.test")

	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	settings := &autoApplySettingsHandlers{queries: queries}
	settings.register(app.Group("/api/v1"), mw, newContract(contractHandlers{autoApplySettingsHandlers: settings}))

	put := func(withCookie bool, bearer string) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/me/auto-apply-settings",
			strings.NewReader(`{"confirm_each":true}`))
		req.Header.Set("Content-Type", "application/json")
		if withCookie {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	if got := put(false, "fhk_whatever"); got != fiber.StatusUnauthorized {
		t.Fatalf("PUT with an API key = %d, want 401", got)
	}
	if got := put(true, ""); got != fiber.StatusOK {
		t.Fatalf("PUT with the cookie = %d, want 200", got)
	}
	if confirmEach, err := queries.GetAutoApplyConfirmEach(context.Background(), userID); err != nil || !confirmEach {
		t.Fatalf("auto_apply_confirm_each = %v err=%v, want true", confirmEach, err)
	}

	get := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/me/auto-apply-settings", nil)
	get.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	resp, err := app.Test(get)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Data struct {
			ConfirmEach bool `json:"confirm_each"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || resp.StatusCode != fiber.StatusOK || !body.Data.ConfirmEach {
		t.Fatalf("GET = %d %+v err=%v, want 200 with confirm_each true", resp.StatusCode, body, err)
	}
}
