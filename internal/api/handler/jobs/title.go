package jobs

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/dict/classify"
)

// titleMaxRunes bounds what /dictionary/title reads. A title is a line, not a description, and
// the walk over the alias table grows with the text.
const titleMaxRunes = 200

// TitleHandlers serves the title dictionary's reading of a typed job title, so the profile's
// role picker resolves "Senior Product Manager" the way ingest files a posting with that
// title. Unauthenticated: it is dictionary data, not user-scoped.
type TitleHandlers struct{}

// NewTitleHandlers returns the title-reading handlers.
func NewTitleHandlers() *TitleHandlers {
	return &TitleHandlers{}
}

// Register mounts the routes; contract is the generated server's handler.
func (h *TitleHandlers) Register(api fiber.Router, contract fiber.Handler) {
	api.Get("/dictionary/title", contract)
}

// ReadTitle backs GET /dictionary/title?q=: classify.Parse over the typed title. A blank q
// reads as nothing rather than failing, since the picker asks while the field is still empty.
func (h *TitleHandlers) ReadTitle(_ context.Context, params apigen.ReadTitleParams) (*apigen.ReadTitleOK, error) {
	q := strings.TrimSpace(params.Q.Value)
	if utf8.RuneCountInString(q) > titleMaxRunes {
		return nil, fiber.NewError(fiber.StatusBadRequest, "q is longer than 200 characters")
	}
	c := classify.Parse(q)
	return &apigen.ReadTitleOK{Data: apigen.TitleReading{
		Category:  optString(c.Category),
		Seniority: optString(c.Seniority),
	}}, nil
}
