//go:build integration

package handler

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/tmc/langchaingo/llms"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/platform/llm"
)

type applySessionView struct {
	Data struct {
		ID     string `json:"id"`
		Preset string `json:"preset"`
		Label  string `json:"label"`
		JobID  *int64 `json:"job_id"`
	} `json:"data"`
}

// The conversation about one automatic application is opened from that application, and
// opening it again from the same drawer returns the same conversation — a second one would
// split the numbered questions from the answers given to them.
func TestApplySessionIsOnePerApplication(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	app, _ := newAssistantApp(pool, iss, &turnModel{})
	userID, cookie := assistantUser(t, pool, iss, "apply-chat@example.test", true)
	jobID := seedApplication(t, pool, userID, "apply-1", "applied")

	open := func() (int, applySessionView) {
		resp := assistantRequest(t, app, fiber.MethodPost,
			"/api/v1/assistant/sessions?preset=apply&job=go-developer-apply-1", cookie, nil)
		defer resp.Body.Close()
		var got applySessionView
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return resp.StatusCode, got
	}

	status, first := open()
	if status != fiber.StatusCreated {
		t.Fatalf("first open: status %d, want 201", status)
	}
	if first.Data.Preset != "apply" || first.Data.JobID == nil || *first.Data.JobID != jobID {
		t.Fatalf("first open = %+v, want an apply session bound to job %d", first.Data, jobID)
	}
	if first.Data.Label == "" {
		t.Error("the apply session is not named after its vacancy")
	}

	status, again := open()
	if status != fiber.StatusOK {
		t.Fatalf("second open: status %d, want 200 for the existing session", status)
	}
	if again.Data.ID != first.Data.ID {
		t.Errorf("second open returned session %s, want the existing %s", again.Data.ID, first.Data.ID)
	}
}

// The application row is the authorisation, as for a rehearsal.
func TestApplySessionNeedsTheCallersApplication(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	app, _ := newAssistantApp(pool, iss, &turnModel{})
	_, cookie := assistantUser(t, pool, iss, "apply-chat-2@example.test", true)
	stranger, _ := assistantUser(t, pool, iss, "apply-chat-3@example.test", true)
	seedApplication(t, pool, stranger, "apply-2", "applied")

	resp := assistantRequest(t, app, fiber.MethodPost,
		"/api/v1/assistant/sessions?preset=apply&job=go-developer-apply-2", cookie, nil)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusNotFound {
		t.Fatalf("apply session on another candidate's application: status %d, want 404", resp.StatusCode)
	}
}

// narrationModel answers with one line and counts how often it was asked; fail makes every
// call an upstream error.
type narrationModel struct {
	calls int
	fail  bool
}

func (m *narrationModel) Chat(_ context.Context, _ []llms.MessageContent, _ []llms.Tool, s llm.ChatStream) (*llms.ContentChoice, error) {
	m.calls++
	if m.fail {
		return nil, errors.New("upstream is down")
	}
	if s.OnText != nil {
		s.OnText("Your application is waiting for two answers.")
	}
	return &llms.ContentChoice{Content: "Your application is waiting for two answers."}, nil
}

func narratedCursor(t *testing.T, pool *pgxpool.Pool, sessionID string) *int64 {
	t.Helper()
	var cur *int64
	if err := pool.QueryRow(context.Background(),
		`SELECT narrated_event_id FROM assistant_sessions WHERE id = $1`, sessionID).Scan(&cur); err != nil {
		t.Fatalf("read cursor: %v", err)
	}
	return cur
}

// The chat catches up on what happened to the application while nobody was looking, once:
// a sync with nothing new costs nothing, and narrating is never charged to the candidate's
// allowance — they did not ask for it.
func TestApplySyncNarratesNewEventsOnce(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	model := &narrationModel{}
	app, h := newAssistantApp(pool, iss, model)
	userID, cookie := assistantUser(t, pool, iss, "apply-sync@example.test", true)
	jobID := seedApplication(t, pool, userID, "apply-sync-1", "applied")
	sess, err := h.store.CreateSession(context.Background(), userID, "apply", nil, &jobID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sync := func() (int, string) {
		resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sess.ID.String()+"/sync", cookie, nil)
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	if status, _ := sync(); status != fiber.StatusNoContent {
		t.Fatalf("sync with no attempt: status %d, want 204", status)
	}
	if model.calls != 0 {
		t.Fatalf("nothing to narrate cost %d model calls", model.calls)
	}

	// Queueing the attempt records its first event (the 0196 trigger).
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2)`, userID, jobID); err != nil {
		t.Fatalf("queue attempt: %v", err)
	}

	status, body := sync()
	if status != fiber.StatusOK {
		t.Fatalf("sync with a new event: status %d, want 200", status)
	}
	if !strings.Contains(body, "waiting for two answers") {
		t.Errorf("the narration did not reach the stream: %s", body)
	}
	if model.calls != 1 {
		t.Errorf("model calls = %d, want 1", model.calls)
	}
	if narratedCursor(t, pool, sess.ID.String()) == nil {
		t.Error("the cursor did not advance past the narrated event")
	}

	if status, _ := sync(); status != fiber.StatusNoContent {
		t.Errorf("second sync: status %d, want 204 — the event was already narrated", status)
	}
	if model.calls != 1 {
		t.Errorf("the same event was narrated twice (model calls = %d)", model.calls)
	}

	var charges int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM usage_ledger WHERE user_id = $1 AND kind = 'consume'`, userID).Scan(&charges); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if charges != 0 {
		t.Errorf("narration was charged %d times to the candidate's allowance", charges)
	}
}

// A narration that never reached the candidate is narrated again on the next sync.
func TestApplySyncKeepsTheCursorWhenTheTurnFails(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	model := &narrationModel{fail: true}
	app, h := newAssistantApp(pool, iss, model)
	userID, cookie := assistantUser(t, pool, iss, "apply-sync-2@example.test", true)
	jobID := seedApplication(t, pool, userID, "apply-sync-2", "applied")
	sess, err := h.store.CreateSession(context.Background(), userID, "apply", nil, &jobID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2)`, userID, jobID); err != nil {
		t.Fatalf("queue attempt: %v", err)
	}

	resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sess.ID.String()+"/sync", cookie, nil)
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)
	if cur := narratedCursor(t, pool, sess.ID.String()); cur != nil {
		t.Errorf("the cursor advanced to %d past a narration that failed", *cur)
	}
}

// A failed narration is retried by the next sync, or by Retry. Retry resumes the turn on the
// note alone (there is no candidate message to re-send), and once it has answered the cursor
// must have moved: nothing else is going to move it, and the next sync would otherwise read
// the same events, append the note again and narrate them a second time.
func TestApplyRetryResumesAFailedNarrationAndMovesTheCursor(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	model := &narrationModel{fail: true}
	app, h := newAssistantApp(pool, iss, model)
	userID, cookie := assistantUser(t, pool, iss, "apply-retry@example.test", true)
	jobID := seedApplication(t, pool, userID, "apply-retry-1", "applied")
	sess, err := h.store.CreateSession(context.Background(), userID, "apply", nil, &jobID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2)`, userID, jobID); err != nil {
		t.Fatalf("queue attempt: %v", err)
	}
	post := func(route string) (int, string) {
		resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sess.ID.String()+route, cookie, nil)
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	// The narration fails, so the cursor stays where it was and the note stays in the transcript.
	if status, _ := post("/sync"); status != fiber.StatusOK {
		t.Fatalf("sync: status %d, want the stream to open before the model fails", status)
	}
	if cur := narratedCursor(t, pool, sess.ID.String()); cur != nil {
		t.Fatalf("the cursor advanced to %d past a narration that failed", *cur)
	}
	notes := func() int {
		var n int
		if err := pool.QueryRow(context.Background(),
			`SELECT count(*) FROM assistant_messages WHERE session_id = $1 AND role = 'system'`, sess.ID).Scan(&n); err != nil {
			t.Fatalf("count notes: %v", err)
		}
		return n
	}
	if notes() != 1 {
		t.Fatalf("the transcript holds %d notes, want the failed narration's", notes())
	}

	// The candidate presses Retry; the model is back.
	model.fail = false
	status, body := post("/retry")
	if status != fiber.StatusOK {
		t.Fatalf("retry: status %d (%s), want 200 — the turn resumes on the note", status, body)
	}
	if !strings.Contains(body, "waiting for two answers") {
		t.Errorf("the retried narration did not reach the stream: %s", body)
	}
	if cur := narratedCursor(t, pool, sess.ID.String()); cur == nil {
		t.Fatal("the cursor did not move after the retried narration; the next sync will repeat it")
	}
	if notes() != 1 {
		t.Errorf("the transcript holds %d notes after the retry, want the original alone", notes())
	}

	// So the next sync has nothing to say.
	if status, _ := post("/sync"); status != fiber.StatusNoContent {
		t.Errorf("the sync after a retried narration: status %d, want 204", status)
	}
}

// A retry that calls a tool before answering leaves a tool row after the note. The cursor must
// still move: the note is what the turn replied to, the tool row is its answer in progress.
func TestApplyRetryMovesTheCursorWhenTheTurnCallsAToolFirst(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	model := &narrationModel{fail: true}
	app, h := newAssistantApp(pool, iss, model)
	userID, cookie := assistantUser(t, pool, iss, "apply-retry-tool@example.test", true)
	jobID := seedApplication(t, pool, userID, "apply-retry-tool-1", "applied")
	sess, err := h.store.CreateSession(context.Background(), userID, "apply", nil, &jobID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2)`, userID, jobID); err != nil {
		t.Fatalf("queue attempt: %v", err)
	}
	post := func(route string) (int, string) {
		resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sess.ID.String()+route, cookie, nil)
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	var queued int64
	if err := pool.QueryRow(context.Background(),
		`SELECT id FROM auto_apply_events WHERE user_id = $1 AND job_id = $2`, userID, jobID).Scan(&queued); err != nil {
		t.Fatalf("queued event: %v", err)
	}

	if status, _ := post("/sync"); status != fiber.StatusOK {
		t.Fatalf("sync: status %d, want the stream to open before the model fails", status)
	}
	if cur := narratedCursor(t, pool, sess.ID.String()); cur != nil {
		t.Fatalf("the cursor advanced to %d past a narration that failed", *cur)
	}

	// The retry lists the attempts first, then answers.
	model.fail = false
	toolThenAnswer := &turnModel{replies: []*llms.ContentChoice{
		callReplyChoice("auto_apply_list", "{}"),
		{Content: "Your application is waiting for two answers."},
	}}
	h.runner = assistant.NewRunner(toolThenAnswer, h.store, assistant.RunnerConfig{})
	if status, body := post("/retry"); status != fiber.StatusOK {
		t.Fatalf("retry: status %d (%s), want 200", status, body)
	}
	var toolRows int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM assistant_messages WHERE session_id = $1 AND role = 'tool'`, sess.ID).Scan(&toolRows); err != nil {
		t.Fatalf("count tool rows: %v", err)
	}
	if toolRows != 1 {
		t.Fatalf("the transcript holds %d tool rows, want the one the scripted call wrote", toolRows)
	}
	if cur := narratedCursor(t, pool, sess.ID.String()); cur == nil || *cur != queued {
		t.Fatalf("cursor after the retry = %v, want %d: the note is still the turn's input behind the tool row", cur, queued)
	}
	if status, _ := post("/sync"); status != fiber.StatusNoContent {
		t.Errorf("the sync after the retried narration: status %d, want 204", status)
	}
}

// An event that lands between the failed sync and the retry was never narrated by the note the
// retry resumed. The cursor must stop at that note, or the newcomer is skipped for good.
func TestApplyRetryLeavesForTheNextSyncTheEventThatCameAfterTheNote(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	model := &narrationModel{fail: true}
	app, h := newAssistantApp(pool, iss, model)
	userID, cookie := assistantUser(t, pool, iss, "apply-retry-late@example.test", true)
	jobID := seedApplication(t, pool, userID, "apply-retry-late-1", "applied")
	sess, err := h.store.CreateSession(context.Background(), userID, "apply", nil, &jobID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO auto_apply_queue (user_id, job_id) VALUES ($1, $2)`, userID, jobID); err != nil {
		t.Fatalf("queue attempt: %v", err)
	}
	post := func(route string) (int, string) {
		resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sess.ID.String()+route, cookie, nil)
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	eventID := func(kind string) int64 {
		var id int64
		if err := pool.QueryRow(context.Background(), `SELECT id FROM auto_apply_events WHERE user_id = $1 AND job_id = $2 AND kind = $3`,
			userID, jobID, kind).Scan(&id); err != nil {
			t.Fatalf("event %q: %v", kind, err)
		}
		return id
	}

	if status, _ := post("/sync"); status != fiber.StatusOK {
		t.Fatalf("sync: status %d, want the stream to open before the model fails", status)
	}
	// The event the failed note was built from, and its timestamp, are fixed history now.
	queued := eventID("queued")
	var noteAt time.Time
	if err := pool.QueryRow(context.Background(),
		`SELECT created_at FROM assistant_messages WHERE session_id = $1 AND role = 'system'`, sess.ID).Scan(&noteAt); err != nil {
		t.Fatalf("note written at: %v", err)
	}
	// A new event lands before the candidate presses Retry, written after the note.
	var late int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO auto_apply_events (user_id, job_id, queue_id, kind, created_at)
		 SELECT $1, $2, id, 'question_asked', $3 FROM auto_apply_queue WHERE user_id = $1 AND job_id = $2 RETURNING id`,
		userID, jobID, noteAt.Add(time.Second)).Scan(&late); err != nil {
		t.Fatalf("late event: %v", err)
	}

	model.fail = false
	if status, body := post("/retry"); status != fiber.StatusOK {
		t.Fatalf("retry: status %d (%s), want 200", status, body)
	}
	if cur := narratedCursor(t, pool, sess.ID.String()); cur == nil || *cur != queued {
		t.Fatalf("cursor after the retry = %v, want %d — the last event the note narrated, not the late %d", cur, queued, late)
	}

	// The next sync finds the newcomer and narrates it.
	if status, body := post("/sync"); status != fiber.StatusOK {
		t.Fatalf("the sync after the retry: status %d (%s), want 200: the late event is still unnarrated", status, body)
	}
	if cur := narratedCursor(t, pool, sess.ID.String()); cur == nil || *cur != late {
		t.Fatalf("cursor after the next sync = %v, want the late event %d", cur, late)
	}
	var notes int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM assistant_messages WHERE session_id = $1 AND role = 'system'`, sess.ID).Scan(&notes); err != nil {
		t.Fatalf("count notes: %v", err)
	}
	if notes != 2 {
		t.Errorf("the transcript holds %d notes, want the failed one's and the late event's", notes)
	}
}

// A retry on an apply conversation that has only a note — no candidate message yet, which is
// exactly the state a failed first narration leaves — is not refused as "nothing to retry".
func TestApplyRetryOnANoteOnlySessionIsNotAConflict(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	app, h := newAssistantApp(pool, iss, &narrationModel{})
	userID, cookie := assistantUser(t, pool, iss, "apply-retry-note@example.test", true)
	jobID := seedApplication(t, pool, userID, "apply-retry-note-1", "applied")
	sess, err := h.store.CreateSession(context.Background(), userID, "apply", nil, &jobID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	note, _ := assistant.EncodeNote("queued")
	if _, err := h.store.Append(context.Background(), sess.ID, note); err != nil {
		t.Fatalf("append note: %v", err)
	}

	resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sess.ID.String()+"/retry", cookie, nil)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("retry on a note-only apply session: status %d, want 200", resp.StatusCode)
	}
}

// Only an apply conversation has an application to catch up on.
func TestSyncRefusesOtherPresets(t *testing.T) {
	pool := startPostgres(t)
	iss := auth.NewIssuer("test-secret", time.Hour)
	app, h := newAssistantApp(pool, iss, &narrationModel{})
	userID, cookie := assistantUser(t, pool, iss, "apply-sync-3@example.test", true)
	sess, err := h.store.CreateSession(context.Background(), userID, "chat", nil, nil)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	resp := assistantRequest(t, app, fiber.MethodPost, "/api/v1/assistant/sessions/"+sess.ID.String()+"/sync", cookie, nil)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusConflict {
		t.Errorf("sync on a chat session: status %d, want 409", resp.StatusCode)
	}
}
