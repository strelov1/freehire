package htmltext

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Excerpt cuts plain text to at most limit bytes, at a space when there is one, and marks
// the cut with an ellipsis, which comes on top of limit.
func Excerpt(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := strings.LastIndexFunc(text[:limit], unicode.IsSpace)
	if cut <= 0 {
		// No space to break at: cut on a character boundary, never inside one.
		cut = limit
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
	}
	return text[:cut] + "…"
}
