//go:build integration

// Integration tests for what a turn costs, against a real Postgres: a chat turn draws on
// the assistant allowance, a spent allowance is a 402 BEFORE the stream opens, a retry of
// an interrupted turn is not charged twice, a failed turn gives its allowance back, and a
// tailoring turn is bounded by its session's ceiling rather than by the assistant
// allowance. Run with: go test -tags=integration ./internal/api/handler/
package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tmc/langchaingo/llms"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/platform/db"
)

// meteredAssistantApp is newAssistantApp with a plan store wired in, which is what makes
// a turn cost anything.
func meteredAssistantApp(t *testing.T, pool *pgxpool.Pool, iss *auth.Issuer, model assistant.Model, cfg plan.Config) *fiber.App {
	t.Helper()
	app, h := newAssistantApp(pool, iss, model)
	h.plans = plan.NewStore(db.New(pool), pool, cfg)
	return app
}

// postTurn sends one message to a session and returns the status and the body.
func postTurn(t *testing.T, app *fiber.App, sessionID, token, text string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, "/api/v1/assistant/sessions/"+sessionID+"/messages",
		strings.NewReader(`{"text":"`+text+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	resp, err := app.Test(req, 10000)
	if err != nil {
		t.Fatalf("post turn: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// usedToday reads the day's counter for a feature, or 0 when nothing was charged.
//
// The day is spelled in UTC rather than as CURRENT_DATE, which is the DATABASE's date: the
// counter is keyed by the UTC day, so a server on any other zone would look up a row the
// code never wrote — a failure that only appears for a few hours around midnight.
func usedToday(t *testing.T, pool *pgxpool.Pool, userID int64, feature plan.Feature) int {
	t.Helper()
	var n int
	err := pool.QueryRow(context.Background(),
		`SELECT used FROM usage_daily WHERE user_id=$1 AND feature=$2 AND day=(now() AT TIME ZONE 'utc')::date`,
		userID, string(feature)).Scan(&n)
	if err != nil {
		return 0
	}
	return n
}

func TestAChatTurnDrawsOnTheAssistantAllowance(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	// Free gets no AI at all, and pro's allowance is unlimited by default; pinned to 1
	// so the one turn this test posts actually goes through.
	cfg := plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureAssistant, 1)
	app := meteredAssistantApp(t, pool, iss, &turnModel{replies: []*llms.ContentChoice{{Content: "hello"}}}, cfg)

	userID, token := assistantSubscriber(t, pool, iss, "turn-charged@example.test", false)
	sessionID := createAssistantSession(t, app, token, assistant.PresetChat)

	if status, _ := postTurn(t, app, sessionID, token, "hi"); status != fiber.StatusOK {
		t.Fatalf("turn status = %d, want 200", status)
	}
	if got := usedToday(t, pool, userID, plan.FeatureAssistant); got != 1 {
		t.Errorf("assistant allowance used = %d, want 1 — the turn was free", got)
	}
}

func TestASpentAssistantAllowanceIs402BeforeTheStreamOpens(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	// One message a day, so the second is refused.
	cfg := plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureAssistant, 1)
	model := &turnModel{replies: []*llms.ContentChoice{{Content: "first"}, {Content: "second"}}}
	app := meteredAssistantApp(t, pool, iss, model, cfg)

	_, token := assistantSubscriber(t, pool, iss, "turn-refused@example.test", false)
	sessionID := createAssistantSession(t, app, token, assistant.PresetChat)

	if status, _ := postTurn(t, app, sessionID, token, "one"); status != fiber.StatusOK {
		t.Fatalf("first turn status = %d, want 200", status)
	}

	status, body := postTurn(t, app, sessionID, token, "two")
	// A real status, not an error frame inside a 200: anything checking status codes —
	// including the SPA deciding whether to show an upgrade prompt — sees only this.
	if status != fiber.StatusPaymentRequired {
		t.Fatalf("second turn status = %d, want 402", status)
	}
	if strings.Contains(body, "event:") || strings.Contains(body, "data:") {
		t.Errorf("the refusal opened an event stream: %q", body)
	}
	if !strings.Contains(body, "allowance") {
		t.Errorf("the 402 body does not carry the allowance: %q", body)
	}
}

func TestATailoringTurnDoesNotDrawOnTheAssistantAllowance(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	// An assistant allowance of one, and a one-turn tailoring ceiling. Tailoring turns draw on
	// no assistant allowance, so two of them leave it untouched — and a paying candidate's
	// session is not stopped at the turn ceiling either: it binds only an unpaid tier, which
	// the paid gate keeps from reaching a turn at all. A real tailoring ceiling of 1 is pinned
	// on the pro plan, since StartSession below spends it.
	cfg := plan.DefaultConfig().Enforcing().
		WithProCeiling(plan.FeatureAssistant, 1).
		WithProCeiling(plan.FeatureTailor, 1)
	cfg.TailorTurnsPerSession = 1
	replies := []*llms.ContentChoice{{Content: "one"}, {Content: "two"}}
	app := meteredAssistantApp(t, pool, iss, &turnModel{replies: replies}, cfg)

	userID, token := assistantSubscriber(t, pool, iss, "tailor-ceiling@example.test", false)
	// Created through the store, not through POST /assistant/sessions: that endpoint mints
	// only the presets that bind to nothing, and a tailoring session binds to a CV. The
	// tailoring bootstrap is what creates one in production, and this is the state it
	// leaves behind.
	sess, err := assistant.NewStore(db.New(pool)).CreateSession(context.Background(), userID, assistant.PresetTailor, nil, nil)
	if err != nil {
		t.Fatalf("create tailoring session: %v", err)
	}
	sessionID := sess.ID.String()

	// The session has to hold a charge, or it was never paid for and runs no turns at all.
	plans := plan.NewStore(db.New(pool), pool, cfg)
	if _, err := plans.StartSession(context.Background(), userID, sessionID); err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	if status, _ := postTurn(t, app, sessionID, token, "first"); status != fiber.StatusOK {
		t.Fatalf("first tailoring turn status = %d, want 200", status)
	}
	if got := usedToday(t, pool, userID, plan.FeatureAssistant); got != 0 {
		t.Errorf("a tailoring turn consumed %d of the assistant allowance, want 0", got)
	}

	if status, _ := postTurn(t, app, sessionID, token, "second"); status != fiber.StatusOK {
		t.Fatalf("second tailoring turn status = %d, want 200 — a subscriber's session has no turn ceiling", status)
	}
	if got := usedToday(t, pool, userID, plan.FeatureAssistant); got != 0 {
		t.Errorf("two tailoring turns consumed %d of the assistant allowance, want 0", got)
	}
}

func TestAFailedTurnGivesItsAllowanceBack(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	// Free gets no AI at all, and pro's allowance is unlimited by default; pinned to 1 for the one turn
	// this test posts (which is charged, then released after the model fails).
	cfg := plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureAssistant, 1)
	// A model that fails: the turn is charged before the first call and must be refunded.
	app := meteredAssistantApp(t, pool, iss, &failingModel{}, cfg)

	userID, token := assistantSubscriber(t, pool, iss, "turn-failed@example.test", false)
	sessionID := createAssistantSession(t, app, token, assistant.PresetChat)

	if status, _ := postTurn(t, app, sessionID, token, "hi"); status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200 — the stream opens before the model is called", status)
	}
	// The release runs on a detached context inside the stream goroutine, so it lands
	// shortly after the response is complete.
	waitFor(t, func() bool { return usedToday(t, pool, userID, plan.FeatureAssistant) == 0 },
		"the failed turn kept its charge; a model fault is ours, not the candidate's")
}

// A turn is charged BEFORE the headers go out, which is the only place a refusal can still
// be a status — but that is also before the session's slot is claimed, and a session already
// running a turn with another queued behind it refuses the next one with a 409.
//
// That turn never reaches the runner, so it owes its allowance back. Without the release a
// candidate whose second tab was a moment too eager pays for a message the server declined
// to run, and nothing anywhere gives it back.
func TestATurnRefusedTheSessionSlotGivesItsAllowanceBack(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	model := newDisconnectModel(t)
	defer model.letGo()
	// Two real turns run here (the one held inside the model, and the one queued behind
	// it) — the third is refused the session slot before it ever reaches the allowance.
	// Free gets no AI at all, and pro's allowance is unlimited by default, so it is pinned to 2 for those.
	cfg := plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureAssistant, 2)
	app := meteredAssistantApp(t, pool, iss, model, cfg)

	userID, token := assistantSubscriber(t, pool, iss, "turn-queue-full@example.test", true)
	sessionID := createSession(t, app, token)
	addr := serveOnSocket(t, app)

	// One turn running, held inside the model.
	running := startTurnInBackground(t, addr, sessionID, token)
	select {
	case <-model.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the first turn never started")
	}

	// One queued behind it. Both of these are turns that will really run, so both keep
	// their charge.
	queued := dialTurn(t, addr, sessionID, token)
	defer func() { _ = queued.Close() }()
	awaitEvent(t, queued, "event: queued")
	charged := usedToday(t, pool, userID, plan.FeatureAssistant)

	// The third is refused the slot: one waiter is a courtesy, a queue a client can grow is
	// a way to hold the process open.
	resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sessionID+"/messages", token,
		map[string]string{"text": "and another thing"})
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusConflict {
		t.Fatalf("third message: status %d, want 409", resp.StatusCode)
	}

	// The release runs on a detached context, so it lands shortly after the 409.
	// Nothing moves: the refused message was turned away before it was metered, so it took
	// no allowance and has none to give back — and it must not give back the queued one's.
	time.Sleep(2 * time.Second)
	if got := usedToday(t, pool, userID, plan.FeatureAssistant); got != charged {
		t.Errorf("the 409 moved the counter from %d to %d; it neither pays for a turn the server declined to run nor refunds the turn still waiting to", charged, got)
	}

	model.letGo()
	<-running
}

// The precheck above is a read; the claim is the guard. Between the two the meter runs, and a
// message that queues in that window is refused the slot AFTER it was charged — so that turn
// must give its charge back. The window is reproduced by filling the registry from inside the
// meter, which is where the time is spent in production.
func TestATurnRefusedTheSlotAfterMeteringGivesItsAllowanceBack(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	cfg := plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureAssistant, 1)
	app, h := newAssistantApp(pool, iss, &turnModel{replies: []*llms.ContentChoice{{Content: "hello"}}})
	h.plans = plan.NewStore(db.New(pool), pool, cfg)
	userID, cookie := assistantSubscriber(t, pool, iss, "turn-claim-refused@example.test", false)
	sessionID := createAssistantSession(t, app, cookie, assistant.PresetChat)

	// A route standing where PostAssistantMessage stands, so the request is a real one and the
	// meter runs on a live context the way production's does.
	var running *turnSlot
	probe := fiber.New(fiber.Config{ErrorHandler: RenderError})
	probe.Post("/probe", markPaidAI(plan.FeatureAssistant), func(c *fiber.Ctx) error {
		sess := assistant.Session{ID: uuid.MustParse(sessionID), UserID: userID, Preset: assistant.PresetChat}
		return h.streamSSE(c, sess, func(fc *fiber.Ctx, s assistant.Session) (turnCharge, bool, error) {
			charge, refused, err := h.meterTurn(fc, s)
			if refused || err != nil {
				return charge, refused, err
			}
			// Charged, and on the ledger: what follows must give exactly this back.
			if charge.ref == "" {
				t.Errorf("the meter returned no reference for a charged turn")
			}
			if used := usedToday(t, pool, userID, plan.FeatureAssistant); used != 1 {
				t.Errorf("assistant usage after metering = %d, want the one turn just charged", used)
			}
			// A turn starts and a message queues behind it while this one is being charged.
			running, _, _ = h.turns.claim(s.ID, func() {})
			_, _, _ = h.turns.claim(s.ID, func() {})
			return charge, false, nil
		}, func(context.Context, *assistant.Runner, *assistant.Registry, string, func(assistant.Event)) error {
			t.Error("a turn refused the slot reached the runner")
			return nil
		})
	})
	resp, err := probe.Test(httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, "/probe", nil), 10000)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != fiber.StatusConflict {
		t.Fatalf("probe: status %d, want the 409 of a refused claim", resp.StatusCode)
	}
	h.turns.release(uuid.MustParse(sessionID), running)
	waitFor(t, func() bool { return usedToday(t, pool, userID, plan.FeatureAssistant) == 0 },
		"the turn refused the slot kept its charge; it never ran, so it owes the allowance back")
}

func TestARetriedTurnIsNotChargedTwice(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	// Free gets no AI at all, and pro's allowance is unlimited by default; pinned to 1 for the one turn
	// this test posts (the retry that follows must not consume a second).
	cfg := plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureAssistant, 1)
	app := meteredAssistantApp(t, pool, iss, &turnModel{replies: []*llms.ContentChoice{{Content: "answer"}}}, cfg)

	userID, token := assistantSubscriber(t, pool, iss, "turn-retried@example.test", false)
	sessionID := createAssistantSession(t, app, token, assistant.PresetChat)

	if status, _ := postTurn(t, app, sessionID, token, "hi"); status != fiber.StatusOK {
		t.Fatalf("first turn status = %d, want 200", status)
	}
	before := usedToday(t, pool, userID, plan.FeatureAssistant)

	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, "/api/v1/assistant/sessions/"+sessionID+"/retry", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	resp, err := app.Test(req, 10000)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	defer resp.Body.Close()

	if got := usedToday(t, pool, userID, plan.FeatureAssistant); got != before {
		t.Errorf("the retry consumed another allowance (%d → %d); resuming an interrupted turn is the same turn", before, got)
	}
}

// waitFor polls until cond holds or the deadline passes, for the detached cleanup a turn
// schedules after its stream is finished.
func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error(msg)
}

// createAssistantSession opens a session of the given preset and returns its id.
func createAssistantSession(t *testing.T, app *fiber.App, token, preset string) string {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, "/api/v1/assistant/sessions",
		strings.NewReader(`{"preset":"`+preset+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer resp.Body.Close()
	var body struct {
		Data struct {
			ID uuid.UUID `json:"id"`
		} `json:"data"`
	}
	decodeJSON(t, resp, &body)
	if body.Data.ID == uuid.Nil {
		t.Fatal("create session returned no id")
	}
	return body.Data.ID.String()
}

// assistantSubscriber is assistantUser on the pro plan. These tests are about how a turn
// draws on an allowance, and free has none to draw on: it is refused before any is read.
func assistantSubscriber(t *testing.T, pool *pgxpool.Pool, iss *auth.Issuer, email string, beta bool) (int64, string) {
	t.Helper()
	id, token := assistantUser(t, pool, iss, email, beta)
	makePro(t, pool, id)
	return id, token
}

// A running or queued turn holds the reference its message will be counted under before it
// has appended that message, so the next message computes the same one. It must take an
// allowance of its own instead of running on the other turn's charge.
func TestAChatTurnTakesItsOwnAllowanceWhenAnotherTurnHoldsItsReference(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	cfg := plan.DefaultConfig().Enforcing().WithProCeiling(plan.FeatureAssistant, 5)
	app, h := newAssistantApp(pool, iss, &turnModel{replies: []*llms.ContentChoice{{Content: "hello"}}})
	h.plans = plan.NewStore(db.New(pool), pool, cfg)

	userID, token := assistantSubscriber(t, pool, iss, "turn-shared-ref@example.test", false)
	sessionID := createAssistantSession(t, app, token, assistant.PresetChat)

	if _, err := h.plans.Consume(context.Background(), userID, plan.FeatureAssistant, sessionID+"#turn-1"); err != nil {
		t.Fatalf("seed the in-flight turn's charge: %v", err)
	}
	if status, _ := postTurn(t, app, sessionID, token, "hi"); status != fiber.StatusOK {
		t.Fatalf("turn status = %d, want 200", status)
	}
	if got := usedToday(t, pool, userID, plan.FeatureAssistant); got != 2 {
		t.Errorf("assistant allowance used = %d, want 2 — the queued turn ran on the other's charge", got)
	}
}
