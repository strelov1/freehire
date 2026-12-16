package handler

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/ai/assistant"
	"github.com/strelov1/freehire/internal/platform/db"
)

// PostAssistantSync catches an apply conversation up on its application. The client calls it
// when the chat opens and periodically while it stays open. With un-narrated events it streams
// one turn over them; with none it answers 204 and the model is never asked.
//
// The turn's input is a status note, not a candidate message, so it is not charged to their
// assistant allowance. The cursor moves only after the turn finished, so a failed narration is
// retried by the next sync — or by Retry, which moves the cursor itself once it has resumed
// the narration (advanceNarrated, called from streamContinue). A backlog longer than a page is
// narrated a page per sync.
func (h *assistantHandlers) PostAssistantSync(c *fiber.Ctx) error {
	sess, err := h.ownedSession(c)
	if err != nil {
		return err
	}
	if sess.Preset != assistant.PresetApply || sess.JobID == nil {
		return fiber.NewError(fiber.StatusConflict, "this conversation is not about an application")
	}
	if h.runner == nil {
		return fiber.NewError(fiber.StatusServiceUnavailable, "the assistant is not available")
	}
	// A cheap look first, so a sync with nothing new answers 204 without taking the session's
	// turn slot.
	ctx := c.Context()
	if _, unseen, err := h.unnarrated(ctx, sess); err != nil {
		return err
	} else if len(unseen) == 0 {
		return c.SendStatus(fiber.StatusNoContent)
	}
	return h.streamSSE(c, sess, unmetered, func(ctx context.Context, runner *assistant.Runner, reg *assistant.Registry, system string, emit func(assistant.Event)) error {
		// Read again now that the slot is ours: a sync that queued behind another turn must
		// narrate what is unseen now, or it narrates the same events twice.
		cursor, unseen, err := h.unnarrated(ctx, sess)
		if err != nil {
			return err
		}
		if len(unseen) == 0 {
			emit(assistant.Event{Kind: assistant.EventResult, StopReason: assistant.StopEndTurn})
			return nil
		}
		note, err := h.applyStatusNote(ctx, sess.UserID, *sess.JobID, unseen)
		if err != nil {
			return err
		}
		if err := runner.RunNote(ctx, sess, reg, system, note, assistant.TurnConfig{}, emit); err != nil {
			return err
		}
		return h.advanceNarrated(ctx, sess, cursor, unseen[len(unseen)-1].ID)
	})
}

// advanceNarrated moves the session's narrated-event cursor to lastID, but only from the
// value the caller read: two narrations racing over the same events both run, and only the
// first to finish moves the cursor, so the second neither rewinds it nor skips past an event
// it never saw. Called once a narration ended without error, by the sync that ran it and by
// a retry that resumed it (see streamContinue).
func (h *assistantHandlers) advanceNarrated(ctx context.Context, sess assistant.Session, previous pgtype.Int8, lastID int64) error {
	moved, err := h.queries.AdvanceAssistantNarratedEvent(context.WithoutCancel(ctx), db.AdvanceAssistantNarratedEventParams{
		NarratedEventID: pgtype.Int8{Int64: lastID, Valid: true},
		ID:              sess.ID,
		UserID:          sess.UserID,
		Previous:        previous,
	})
	if err == nil && moved == 0 {
		log.Printf("assistant: apply session %s cursor moved under a running narration", sess.ID)
	}
	return err
}

// unnarrated reads the session's cursor and the application's events after it, oldest
// first, one page at a time.
func (h *assistantHandlers) unnarrated(ctx context.Context, sess assistant.Session) (pgtype.Int8, []db.ListAutoApplyEventsAfterRow, error) {
	cursor, err := h.queries.GetAssistantNarratedEvent(ctx, db.GetAssistantNarratedEventParams{ID: sess.ID, UserID: sess.UserID})
	if err != nil {
		return pgtype.Int8{}, nil, err
	}
	events, err := h.queries.ListAutoApplyEventsAfter(ctx, db.ListAutoApplyEventsAfterParams{
		UserID: sess.UserID, JobID: *sess.JobID, AfterID: cursor.Int64,
	})
	return cursor, events, err
}

// unmetered is the meter for a turn the candidate did not ask for.
func unmetered(*fiber.Ctx, assistant.Session) (turnCharge, bool, error) {
	return turnCharge{}, false, nil
}

// applyStatusNote is what the model is told: the events since it last spoke and where the
// attempt stands now (the auto_apply_get view), so open questions arrive with the note.
func (h *assistantHandlers) applyStatusNote(ctx context.Context, userID, jobID int64, events []db.ListAutoApplyEventsAfterRow) (string, error) {
	var b strings.Builder
	b.WriteString("Since you last spoke to the candidate, the application's history recorded:\n")
	for _, e := range events {
		fmt.Fprintf(&b, "- %s %s", e.CreatedAt.Time.UTC().Format("2006-01-02 15:04 UTC"), e.Kind)
		if string(e.Detail) != "{}" {
			fmt.Fprintf(&b, " %s", e.Detail)
		}
		b.WriteString("\n")
	}
	job, err := h.queries.GetJob(ctx, jobID)
	if err != nil {
		return "", err
	}
	view, err := h.autoApplyView(ctx, userID, job.PublicSlug, h.origin)
	if err != nil {
		// A cancelled or never-started attempt has no live view; the events say enough.
		return b.String(), nil
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return "", err
	}
	b.WriteString("\nWhere it stands now (as auto_apply_get returns it):\n")
	b.Write(raw)
	return b.String(), nil
}
