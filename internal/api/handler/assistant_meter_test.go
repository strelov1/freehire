package handler

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/valyala/fasthttp"

	"github.com/strelov1/freehire/internal/identity/auth"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/platform/db"
)

// A third message to a session that already runs a turn and holds a waiter is refused BEFORE
// the allowance is read, so a busy conversation is neither charged nor reported as an
// exhausted plan. streamSSE is driven the way the handlers drive it, with a meter that
// records whether it was reached at all.
func TestAFullQueueIsRefusedBeforeMetering(t *testing.T) {
	sess := assistant.Session{ID: uuid.New(), UserID: 7, Preset: assistant.PresetChat}
	h := &assistantHandlers{maxPrompt: defaultAssistantMaxPrompt, queries: db.New(&countOnlyDB{})}
	// Built on the handler itself: the registry holds a mutex, so it is never copied.
	running, _, _ := h.turns.claim(sess.ID, func() {})
	_, waiter, err := h.turns.claim(sess.ID, func() {})
	if err != nil || waiter == nil {
		t.Fatalf("queue a waiter behind the running turn: %v", err)
	}
	defer h.turns.release(sess.ID, running)

	metered := 0
	c, app := acquireCtx(t)
	defer app.ReleaseCtx(c)
	// Marked the way the paid-AI gate marks a request: streamSSE binds the runner before
	// the queue precheck, and an unmarked context fails closed before anything else.
	c.SetUserContext(plan.WithPaidAI(c.UserContext()))
	err = h.streamSSE(c, sess, func(*fiber.Ctx, assistant.Session) (turnCharge, bool, error) {
		metered++
		return turnCharge{}, false, nil
	}, func(context.Context, *assistant.Runner, *assistant.Registry, string, func(assistant.Event)) error {
		return nil
	})
	var httpErr *fiber.Error
	if !errors.As(err, &httpErr) || httpErr.Code != fiber.StatusConflict {
		t.Errorf("err = %v, want a 409", err)
	}
	if metered != 0 {
		t.Errorf("the meter ran %d time(s) for a message the queue had already refused", metered)
	}
}

// Every reference a new message may take is already held (a running or queued turn reserved
// it before appending its message): the request is refused rather than running for free.
func TestAFreshChargeIsRefusedWhenEveryReferenceIsHeld(t *testing.T) {
	c, app := acquireCtx(t)
	defer app.ReleaseCtx(c)
	asked := map[string]bool{}
	_, refused, err := (&assistantHandlers{}).chargeTurn(c, assistant.Session{ID: sessionUUID, UserID: 7}, 1, true,
		func(ref string) (plan.Decision, error) {
			asked[ref] = true
			// A held reference answers "already paid for", so no allowance moves.
			return plan.Decision{Allowed: true}, nil
		})
	if !refused {
		t.Errorf("refused = %v (err %v), want the 409", refused, err)
	}
	var httpErr *fiber.Error
	if !errors.As(err, &httpErr) || httpErr.Code != fiber.StatusConflict {
		t.Errorf("err = %v, want a 409", err)
	}
	for i := 1; i <= turnRefAttempts; i++ {
		if !asked[turnRef(sessionUUID, i)] {
			t.Errorf("reference %s was never tried", turnRef(sessionUUID, i))
		}
	}
}

// The first free reference is the one taken: a held reference does not make the message free.
func TestAFreshChargeTakesTheFirstFreeReference(t *testing.T) {
	c, app := acquireCtx(t)
	defer app.ReleaseCtx(c)
	charge, refused, err := (&assistantHandlers{}).chargeTurn(c, assistant.Session{ID: sessionUUID, UserID: 7}, 1, true,
		func(ref string) (plan.Decision, error) {
			if ref == turnRef(sessionUUID, 1) {
				return plan.Decision{Allowed: true}, nil // held by the turn in flight
			}
			return plan.Decision{Allowed: true, Charge: 1}, nil
		})
	if refused || err != nil || charge.ref != turnRef(sessionUUID, 2) {
		t.Errorf("got (%+v, %v, %v), want the second reference charged", charge, refused, err)
	}
}

// A retry is charged under the counted turn's own reference: the message already exists, so
// a second charge under a fresh number would bill the candidate twice for one question.
func TestARetryChargesUnderTheCountedTurn(t *testing.T) {
	c, app := acquireCtx(t)
	defer app.ReleaseCtx(c)
	charge, refused, err := (&assistantHandlers{}).chargeTurn(c, assistant.Session{ID: sessionUUID, UserID: 7}, 2, false,
		func(ref string) (plan.Decision, error) {
			if ref != turnRef(sessionUUID, 2) {
				t.Errorf("retry asked for %s, want the counted turn's reference", ref)
			}
			return plan.Decision{Allowed: true}, nil
		})
	if refused || err != nil || charge.ref != "" {
		t.Errorf("got (%+v, %v, %v), want nothing owed on an already-paid reference", charge, refused, err)
	}
}

// A session with zero counted turns has nothing a retry could owe or draw on: its only input
// is a status note, which is unmetered, and so is resuming it. Metering is ON here (a plan
// store is wired), so the path under test is the count and not the no-meter exit.
//
// What is asserted is that the METER was never asked. The return value alone cannot tell:
// a plan store that cannot read its ledger fails OPEN (a logged error and an unmetered turn),
// so a retry that went on to charge against a dead ledger would look identical to one that
// never tried.
func TestARetryOfZeroTurnsChargesNothing(t *testing.T) {
	d := &countOnlyDB{turns: 0}
	h := &assistantHandlers{plans: plan.NewStore(db.New(d), nil, plan.DefaultConfig()), queries: db.New(d)}
	c, app := acquireCtx(t)
	defer app.ReleaseCtx(c)
	charge, refused, err := h.meterRetry(c, assistant.Session{ID: sessionUUID, Preset: assistant.PresetChat})
	if refused || err != nil || charge != (turnCharge{}) {
		t.Errorf("got (%+v, %v, %v), want an unmetered pass-through", charge, refused, err)
	}
	// Exactly the one read: how many turns the session has run. Nothing may follow it.
	if d.asked != 1 {
		t.Errorf("the meter was asked %d time(s), want only the turn count", d.asked)
	}
}

// The generic routes answer a support session 404, so it cannot be driven through, or
// deleted out of, the bounds its own route keeps (a free admission with its own meter).
func TestTheGenericRoutesHideASupportSession(t *testing.T) {
	support := assistant.Session{ID: sessionUUID, UserID: 7, Preset: assistant.PresetSupport}
	h := &assistantHandlers{store: assistant.NewStore(&singleSessionQueries{sess: support})}
	// The user id is put in the context the way the adaptor passes Fiber's Locals on.
	ctx := context.WithValue(context.Background(), auth.LocalsUserID, int64(7)) //nolint:staticcheck // Fiber Locals keys are plain strings
	if _, err := h.ownedSessionByID(ctx, sessionUUID.String()); !errors.Is(err, errSessionNotFound) {
		t.Errorf("a support session through the generic route: err %v, want errSessionNotFound", err)
	}
	// The same session read by the support surface is found, so the 404 is the rule and not a fixture.
	if _, err := h.store.Session(ctx, sessionUUID, 7); err != nil {
		t.Errorf("the store itself did not find the support session: %v", err)
	}
}

// singleSessionQueries is an in-memory assistant.Queries holding one session and nothing else.
type singleSessionQueries struct{ sess assistant.Session }

func (q *singleSessionQueries) GetAssistantSession(_ context.Context, arg db.GetAssistantSessionParams) (db.GetAssistantSessionRow, error) {
	if q.sess.ID != arg.ID || q.sess.UserID != arg.UserID {
		return db.GetAssistantSessionRow{}, pgx.ErrNoRows
	}
	return db.GetAssistantSessionRow{ID: q.sess.ID, UserID: q.sess.UserID, Preset: q.sess.Preset, CvID: q.sess.CVID, JobID: q.sess.JobID}, nil
}
func (*singleSessionQueries) CreateAssistantSession(context.Context, db.CreateAssistantSessionParams) (db.CreateAssistantSessionRow, error) {
	return db.CreateAssistantSessionRow{}, pgx.ErrNoRows
}
func (*singleSessionQueries) ListAssistantChatSessions(context.Context, int64) ([]db.ListAssistantChatSessionsRow, error) {
	return nil, nil
}
func (*singleSessionQueries) GetAssistantSessionForJob(context.Context, db.GetAssistantSessionForJobParams) (db.GetAssistantSessionForJobRow, error) {
	return db.GetAssistantSessionForJobRow{}, pgx.ErrNoRows
}
func (*singleSessionQueries) GetEmptyAssistantSession(context.Context, db.GetEmptyAssistantSessionParams) (db.GetEmptyAssistantSessionRow, error) {
	return db.GetEmptyAssistantSessionRow{}, pgx.ErrNoRows
}
func (*singleSessionQueries) DeleteAssistantSession(context.Context, db.DeleteAssistantSessionParams) (int64, error) {
	return 0, nil
}
func (*singleSessionQueries) TouchAssistantSession(context.Context, db.TouchAssistantSessionParams) error {
	return nil
}
func (*singleSessionQueries) SetAssistantSessionLabel(context.Context, db.SetAssistantSessionLabelParams) error {
	return nil
}
func (*singleSessionQueries) AppendAssistantMessage(context.Context, db.AppendAssistantMessageParams) (db.AssistantMessage, error) {
	return db.AssistantMessage{}, pgx.ErrNoRows
}
func (*singleSessionQueries) ListAssistantMessages(context.Context, uuid.UUID) ([]db.AssistantMessage, error) {
	return nil, nil
}
func (*singleSessionQueries) ListRecentAssistantMessages(context.Context, db.ListRecentAssistantMessagesParams) ([]db.AssistantMessage, error) {
	return nil, nil
}

// countOnlyDB is a db.DBTX answering CountAssistantUserTurns with a fixed count and refusing
// everything else; asked counts the queries it saw.
type countOnlyDB struct {
	turns int64
	asked int
}

func (d *countOnlyDB) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	d.asked++
	if !strings.Contains(query, "CountAssistantUserTurns") {
		return errRow{cause: errors.New("countOnlyDB: the meter went past the turn count: " + firstLine(query))}
	}
	return countRow{n: d.turns}
}
func (*countOnlyDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("countOnlyDB: Exec not expected")
}
func (*countOnlyDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("countOnlyDB: Query not expected")
}
func (*countOnlyDB) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errors.New("countOnlyDB: CopyFrom not expected")
}
func (*countOnlyDB) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }

// countRow scans one integer.
type countRow struct{ n int64 }

func (r countRow) Scan(dest ...any) error {
	p, ok := dest[0].(*int64)
	if !ok {
		return errors.New("countRow: want one *int64")
	}
	*p = r.n
	return nil
}

// sessionUUID is a fixed id, so a failure names a stable value.
var sessionUUID = uuid.MustParse("11111111-1111-4111-8111-111111111111")

// acquireCtx hands back a Fiber context over a bare request, for handler paths that take a
// *fiber.Ctx and read nothing else from it (the same stand-in cv_cover_letter_test uses).
func acquireCtx(t *testing.T) (*fiber.Ctx, *fiber.App) {
	t.Helper()
	app := fiber.New()
	return app.AcquireCtx(&fasthttp.RequestCtx{}), app
}

var _ assistant.Queries = (*singleSessionQueries)(nil)
var _ db.DBTX = (*countOnlyDB)(nil)
