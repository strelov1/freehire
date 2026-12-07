package handler

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/tmc/langchaingo/llms"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/llm"
)

const retrySession = "11111111-1111-4111-8111-111111111111"

// transcriptQueries is an in-memory assistant.Queries: one session, its transcript, and
// how many of its messages are the candidate's own.
// seededMessageBase is when a message seeded straight into a fake transcript was written.
var seededMessageBase = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type transcriptQueries struct {
	sess     assistant.Session
	messages []assistant.Message
	// seq is the last sequence number assigned, as the real INSERT computes the next one.
	seq int32
	// writtenAt is each message's created_at by seq, for the note that bounds a narration.
	// A message with no entry was written a minute after the base time, in seq order.
	writtenAt map[int32]time.Time
}

func (q *transcriptQueries) createdAt(seq int32) pgtype.Timestamptz {
	if at, ok := q.writtenAt[seq]; ok {
		return pgtype.Timestamptz{Time: at, Valid: true}
	}
	// Seeded directly rather than appended; the test did not say when, so: in seq order.
	return pgtype.Timestamptz{Time: seededMessageBase.Add(time.Duration(seq) * time.Second), Valid: true}
}

func (q *transcriptQueries) CreateAssistantSession(context.Context, db.CreateAssistantSessionParams) (db.CreateAssistantSessionRow, error) {
	return db.CreateAssistantSessionRow{}, pgx.ErrNoRows
}

func (q *transcriptQueries) ListAssistantChatSessions(context.Context, int64) ([]db.ListAssistantChatSessionsRow, error) {
	return nil, nil
}

func (q *transcriptQueries) GetAssistantSession(_ context.Context, arg db.GetAssistantSessionParams) (db.GetAssistantSessionRow, error) {
	if q.sess.ID != arg.ID || q.sess.UserID != arg.UserID {
		return db.GetAssistantSessionRow{}, pgx.ErrNoRows
	}
	return db.GetAssistantSessionRow{ID: q.sess.ID, UserID: q.sess.UserID, Preset: q.sess.Preset, CvID: q.sess.CVID, JobID: q.sess.JobID}, nil
}

func (q *transcriptQueries) GetAssistantSessionForJob(context.Context, db.GetAssistantSessionForJobParams) (db.GetAssistantSessionForJobRow, error) {
	return db.GetAssistantSessionForJobRow{}, pgx.ErrNoRows
}

func (q *transcriptQueries) GetEmptyAssistantSession(context.Context, db.GetEmptyAssistantSessionParams) (db.GetEmptyAssistantSessionRow, error) {
	return db.GetEmptyAssistantSessionRow{}, pgx.ErrNoRows
}

func (q *transcriptQueries) DeleteAssistantSession(context.Context, db.DeleteAssistantSessionParams) (int64, error) {
	return 0, nil
}

func (*transcriptQueries) TouchAssistantSession(context.Context, db.TouchAssistantSessionParams) error {
	return nil
}

func (*transcriptQueries) SetAssistantSessionLabel(context.Context, db.SetAssistantSessionLabelParams) error {
	return nil
}

func (q *transcriptQueries) AppendAssistantMessage(_ context.Context, arg db.AppendAssistantMessageParams) (db.AssistantMessage, error) {
	q.seq++
	msg := assistant.Message{Seq: q.seq, Role: arg.Role, Content: arg.Content}
	q.messages = append(q.messages, msg)
	return db.AssistantMessage{SessionID: arg.SessionID, Seq: msg.Seq, Role: msg.Role, Content: msg.Content}, nil
}

func (q *transcriptQueries) ListAssistantMessages(context.Context, uuid.UUID) ([]db.AssistantMessage, error) {
	out := make([]db.AssistantMessage, 0, len(q.messages))
	for _, m := range q.messages {
		out = append(out, db.AssistantMessage{SessionID: q.sess.ID, Seq: m.Seq, Role: m.Role, Content: m.Content, CreatedAt: q.createdAt(m.Seq)})
	}
	return out, nil
}

func (q *transcriptQueries) ListRecentAssistantMessages(_ context.Context, arg db.ListRecentAssistantMessagesParams) ([]db.AssistantMessage, error) {
	// Newest limit rows first, the way the real query returns them.
	n := len(q.messages)
	lo := n - int(arg.Limit)
	if lo < 0 {
		lo = 0
	}
	var out []db.AssistantMessage
	for i := n - 1; i >= lo; i-- {
		m := q.messages[i]
		out = append(out, db.AssistantMessage{SessionID: q.sess.ID, Seq: m.Seq, Role: m.Role, Content: m.Content, CreatedAt: q.createdAt(m.Seq)})
	}
	return out, nil
}

// applyQueries is the rest of what the apply paths ask of *db.Queries: the candidate's language
// (a failure falls back to "en"), the narrated-event cursor and the application's events.
type applyQueries struct {
	turns    int64
	cursor   pgtype.Int8
	advanced []int64     // every id the cursor was moved to, in order
	events   []int64     // event ids after the cursor
	eventAt  []time.Time // each event's created_at; unset is one written before any note
	// transcript answers ListAssistantMessages, which the retry reads for the note's time.
	transcript *transcriptQueries
}

func (q *applyQueries) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	switch {
	case strings.Contains(query, "GetUserLanguage"):
		return errRow{cause: errors.New("no language saved")}
	case strings.Contains(query, "CountAssistantUserTurns"):
		return oneInt64Row{n: q.turns}
	case strings.Contains(query, "GetAssistantNarratedEvent"):
		return scanRow{func(dest ...any) error {
			*(dest[0].(*pgtype.Int8)) = q.cursor
			return nil
		}}
	}
	return errRow{cause: errors.New("unexpected query: " + firstLine(query))}
}

func (q *applyQueries) Query(_ context.Context, query string, _ ...any) (pgx.Rows, error) {
	switch {
	case strings.Contains(query, "ListAutoApplyEventsAfter"):
		return &int64Rows{ids: q.events, at: q.eventAt}, nil
	case strings.Contains(query, "ListAssistantMessages"):
		rows, err := q.transcript.ListAssistantMessages(context.Background(), q.transcript.sess.ID)
		if err != nil {
			return nil, err
		}
		return &transcriptRows{rows: rows}, nil
	}
	return nil, errors.New("unexpected query: " + firstLine(query))
}

// transcriptRows is pgx.Rows over ListAssistantMessages's columns: session_id, seq, role,
// content, created_at.
type transcriptRows struct {
	rows []db.AssistantMessage
	next int
}

func (r *transcriptRows) Next() bool { r.next++; return r.next <= len(r.rows) }
func (r *transcriptRows) Scan(dest ...any) error {
	m := r.rows[r.next-1]
	*(dest[0].(*uuid.UUID)) = m.SessionID
	*(dest[1].(*int32)) = m.Seq
	*(dest[2].(*string)) = m.Role
	*(dest[3].(*json.RawMessage)) = m.Content
	*(dest[4].(*pgtype.Timestamptz)) = m.CreatedAt
	return nil
}
func (r *transcriptRows) Err() error                                   { return nil }
func (r *transcriptRows) Close()                                       {}
func (r *transcriptRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *transcriptRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *transcriptRows) Conn() *pgx.Conn                              { return nil }
func (r *transcriptRows) RawValues() [][]byte                          { return nil }
func (r *transcriptRows) Values() ([]any, error)                       { return nil, nil }
func (r *transcriptRows) TypeMap() *pgtype.Map                         { return nil }

func (q *applyQueries) Exec(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	if !strings.Contains(query, "AdvanceAssistantNarratedEvent") {
		return pgconn.CommandTag{}, errors.New("unexpected exec: " + firstLine(query))
	}
	// Args as the generated code passes them: narrated_event_id, id, user_id, previous. The
	// move is the compare-and-swap the query is: only from the previous value the caller read.
	next, previous := args[0].(pgtype.Int8), args[3].(pgtype.Int8)
	if previous != q.cursor {
		return pgconn.NewCommandTag("UPDATE 0"), nil
	}
	q.advanced = append(q.advanced, next.Int64)
	q.cursor = next
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (*applyQueries) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errors.New("CopyFrom not expected")
}

func (*applyQueries) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// scanRow scans through a function.
type scanRow struct{ scan func(dest ...any) error }

func (r scanRow) Scan(dest ...any) error { return r.scan(dest...) }

// oneInt64Row scans one integer.
type oneInt64Row struct{ n int64 }

func (r oneInt64Row) Scan(dest ...any) error {
	*(dest[0].(*int64)) = r.n
	return nil
}

// int64Rows is pgx.Rows over ListAutoApplyEventsAfter's columns: id, queue_id, kind, detail,
// created_at.
type int64Rows struct {
	ids  []int64
	at   []time.Time
	next int
}

// writtenAt is the current event's created_at: the one the test gave, or the base time a
// minute before seededMessageBase — before any note — in id order, as the table's default.
func (r *int64Rows) writtenAt() time.Time {
	if r.next-1 < len(r.at) {
		return r.at[r.next-1]
	}
	return seededMessageBase.Add(-time.Minute + time.Duration(r.next-1)*time.Second)
}

func (r *int64Rows) Next() bool { r.next++; return r.next <= len(r.ids) }
func (r *int64Rows) Scan(dest ...any) error {
	i := r.next - 1
	*(dest[0].(*int64)) = r.ids[i]
	*(dest[1].(*int64)) = 0
	*(dest[2].(*string)) = "submitted"
	*(dest[3].(*[]byte)) = []byte("{}")
	*(dest[4].(*pgtype.Timestamptz)) = pgtype.Timestamptz{Time: r.writtenAt(), Valid: true}
	return nil
}
func (r *int64Rows) Err() error                                   { return nil }
func (r *int64Rows) Close()                                       {}
func (r *int64Rows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *int64Rows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *int64Rows) Conn() *pgx.Conn                              { return nil }
func (r *int64Rows) RawValues() [][]byte                          { return nil }
func (r *int64Rows) Values() ([]any, error)                       { return nil, nil }
func (r *int64Rows) TypeMap() *pgtype.Map                         { return nil }

// lineModel answers every call with one line of text and counts the calls.
type lineModel struct{ calls int }

func (m *lineModel) Chat(_ context.Context, _ []llms.MessageContent, _ []llms.Tool, s llm.ChatStream) (*llms.ContentChoice, error) {
	m.calls++
	if s.OnText != nil {
		s.OnText("Submitted.")
	}
	return &llms.ContentChoice{Content: "Submitted."}, nil
}

// retryApp mounts the retry and sync routes over an in-memory store and a one-line model.
func retryApp(t *testing.T, q *transcriptQueries, aq *applyQueries, model assistant.Model) (*fiber.App, *assistantHandlers) {
	t.Helper()
	store := assistant.NewStore(q)
	aq.transcript = q
	h := &assistantHandlers{store: store, runner: assistant.NewRunner(model, store, assistant.RunnerConfig{}), queries: db.New(aq), maxPrompt: defaultAssistantMaxPrompt}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	gate := func(c *fiber.Ctx) error {
		c.Locals(auth.LocalsUserID, int64(7))
		// The paid-AI mark the real mw.paidAI leaves: the runner binds before anything else.
		c.SetUserContext(plan.WithPaidAI(c.UserContext()))
		return c.Next()
	}
	app.Post("/assistant/sessions/:id/retry", gate, h.PostAssistantRetry)
	app.Post("/assistant/sessions/:id/sync", gate, h.PostAssistantSync)
	return app, h
}

func postAssistant(t *testing.T, app *fiber.App, method, path string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	resp, err := app.Test(req, 10000)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// An apply conversation's first input can be a sync's status note, with no candidate message
// yet. When that narration fails the client offers Retry, which must resume the turn — the
// runner does (it continues on a user or a system message) — and not refuse with a 409.
func TestRetryResumesANoteStartedApplySession(t *testing.T) {
	jobID := int64(42)
	sess := assistant.Session{ID: uuid.MustParse(retrySession), UserID: 7, Preset: assistant.PresetApply, JobID: &jobID}
	note, _ := assistant.EncodeNote("the application was submitted")
	q := &transcriptQueries{sess: sess, seq: 1, messages: []assistant.Message{{Seq: 1, Role: assistant.RoleNote, Content: note.Content}}}
	model := &lineModel{}
	app, _ := retryApp(t, q, &applyQueries{}, model)

	status, body := postAssistant(t, app, fiber.MethodPost, "/assistant/sessions/"+retrySession+"/retry")
	if status != fiber.StatusOK {
		t.Fatalf("retry on a note-started apply session: status %d (%s), want a 200 stream", status, body)
	}
	for _, want := range []string{"event: assistant_text", "event: result"} {
		if !strings.Contains(body, want) {
			t.Errorf("stream is missing %q:\n%s", want, body)
		}
	}
	if model.calls != 1 {
		t.Errorf("model calls = %d, want 1", model.calls)
	}
	// The transcript reads note then answer: a retry appends no second input.
	if roles := rolesOf(q.messages); strings.Join(roles, ",") != "system,assistant" {
		t.Errorf("transcript roles = %v, want system,assistant", roles)
	}
}

// A session with nothing in it has no turn to resume: the 409 stands.
func TestRetryStillRefusesAnEmptySession(t *testing.T) {
	sess := assistant.Session{ID: uuid.MustParse(retrySession), UserID: 7, Preset: assistant.PresetApply}
	model := &lineModel{}
	app, _ := retryApp(t, &transcriptQueries{sess: sess}, &applyQueries{}, model)

	status, body := postAssistant(t, app, fiber.MethodPost, "/assistant/sessions/"+retrySession+"/retry")
	if status != fiber.StatusConflict {
		t.Errorf("retry on an empty session: status %d (%s), want 409", status, body)
	}
	if model.calls != 0 {
		t.Errorf("the model was asked %d time(s) about an empty session", model.calls)
	}
}

func rolesOf(msgs []assistant.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Role)
	}
	return out
}

// A retried narration is the same events the failed sync read. Once the resumed turn has
// answered, the cursor must have moved past them — otherwise the next sync reads them again,
// appends the note a second time and the model narrates the same events twice.
func TestARetriedNarrationMovesTheCursorSoTheNextSyncStaysQuiet(t *testing.T) {
	jobID := int64(42)
	sess := assistant.Session{ID: uuid.MustParse(retrySession), UserID: 7, Preset: assistant.PresetApply, JobID: &jobID}
	note, _ := assistant.EncodeNote("the application was submitted")
	q := &transcriptQueries{sess: sess, seq: 1, messages: []assistant.Message{{Seq: 1, Role: assistant.RoleNote, Content: note.Content}}}
	aq := &applyQueries{events: []int64{41, 42}}
	model := &lineModel{}
	app, _ := retryApp(t, q, aq, model)

	if status, body := postAssistant(t, app, fiber.MethodPost, "/assistant/sessions/"+retrySession+"/retry"); status != fiber.StatusOK {
		t.Fatalf("retry: status %d (%s), want 200", status, body)
	}
	if len(aq.advanced) != 1 || aq.advanced[0] != 42 {
		t.Fatalf("cursor moves after the retry = %v, want one move to the newest unseen event, 42", aq.advanced)
	}

	// The next sync sees nothing unnarrated and answers 204 without asking the model.
	aq.cursor = pgtype.Int8{Int64: 42, Valid: true}
	aq.events = nil
	status, _ := postAssistant(t, app, fiber.MethodPost, "/assistant/sessions/"+retrySession+"/sync")
	if status != fiber.StatusNoContent {
		t.Errorf("the sync after a retried narration: status %d, want 204", status)
	}
	if model.calls != 1 {
		t.Errorf("model calls = %d, want the retry's alone", model.calls)
	}
	if notes := countRole(q.messages, assistant.RoleNote); notes != 1 {
		t.Errorf("the transcript holds %d copies of the note, want 1", notes)
	}
}

// An event that lands between the failed sync and the retry was never narrated by the note the
// retry resumed, so the cursor must stop at the note and leave the newcomer for the next sync
// (which narrates it end to end: TestApplyRetryLeavesForTheNextSyncTheEventThatCameAfterTheNote).
func TestARetriedNarrationStopsAtTheEventsTheNoteWasBuiltFrom(t *testing.T) {
	jobID := int64(42)
	sess := assistant.Session{ID: uuid.MustParse(retrySession), UserID: 7, Preset: assistant.PresetApply, JobID: &jobID}
	note, _ := assistant.EncodeNote("the application was submitted")
	noteAt := seededMessageBase.Add(time.Hour)
	q := &transcriptQueries{
		sess: sess, seq: 1,
		messages:  []assistant.Message{{Seq: 1, Role: assistant.RoleNote, Content: note.Content}},
		writtenAt: map[int32]time.Time{1: noteAt},
	}
	aq := &applyQueries{events: []int64{41, 42}, eventAt: []time.Time{noteAt.Add(-time.Minute), noteAt.Add(time.Minute)}}
	model := &lineModel{}
	app, _ := retryApp(t, q, aq, model)

	if status, body := postAssistant(t, app, fiber.MethodPost, "/assistant/sessions/"+retrySession+"/retry"); status != fiber.StatusOK {
		t.Fatalf("retry: status %d (%s), want 200", status, body)
	}
	if len(aq.advanced) != 1 || aq.advanced[0] != 41 {
		t.Fatalf("cursor after the retry = %v, want one move to 41 alone — event 42 came after the note and was never narrated", aq.advanced)
	}
	if model.calls != 1 {
		t.Errorf("model calls = %d, want the retry's alone", model.calls)
	}
}

// A retried turn may call a tool before it answers, which leaves a tool row after the note
// (note, assistant, tool, assistant). The note is still what the turn replied to: the tool row
// is its answer in progress. The cursor must still move.
func TestARetriedNarrationMovesTheCursorAfterTheTurnCalledATool(t *testing.T) {
	jobID := int64(42)
	sess := assistant.Session{ID: uuid.MustParse(retrySession), UserID: 7, Preset: assistant.PresetApply, JobID: &jobID}
	note, _ := assistant.EncodeNote("the application was submitted")
	// The rows the runner writes for a tool call, in its stored shape (assistantContent and
	// toolResultContent): the call, its result, the answer.
	call := assistant.Message{Seq: 2, Role: assistant.RoleAssistant, Content: json.RawMessage(`{"tool_calls":[{"id":"call_1","name":"auto_apply_list","arguments":"{}"}]}`)}
	result := assistant.Message{Seq: 3, Role: assistant.RoleTool, Content: json.RawMessage(`{"tool_call_id":"call_1","name":"auto_apply_list","result":"one attempt, waiting for two answers"}`)}
	q := &transcriptQueries{sess: sess, seq: 3, messages: []assistant.Message{{Seq: 1, Role: assistant.RoleNote, Content: note.Content}, call, result}}
	aq := &applyQueries{events: []int64{41}}
	app, _ := retryApp(t, q, aq, &lineModel{})

	if status, body := postAssistant(t, app, fiber.MethodPost, "/assistant/sessions/"+retrySession+"/retry"); status != fiber.StatusOK {
		t.Fatalf("retry: status %d (%s), want 200", status, body)
	}
	if len(aq.advanced) != 1 || aq.advanced[0] != 41 {
		t.Fatalf("cursor after the retry = %v, want one move to 41: the note is still the turn's input behind the tool row", aq.advanced)
	}
}

func countRole(msgs []assistant.Message, role string) int {
	n := 0
	for _, m := range msgs {
		if m.Role == role {
			n++
		}
	}
	return n
}

var (
	_ assistant.Queries = (*transcriptQueries)(nil)
	_ db.DBTX           = (*applyQueries)(nil)
	_ assistant.Model   = (*lineModel)(nil)
	_ pgx.Rows          = (*int64Rows)(nil)
	_ pgx.Rows          = (*transcriptRows)(nil)
)
