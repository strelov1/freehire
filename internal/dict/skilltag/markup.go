package skilltag

import (
	"html"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// htmlTagRE matches an HTML tag; descriptions are raw ATS HTML, so tags are
// replaced with a space before matching to keep markup tokens (div, href) out of
// the result and to avoid gluing words across a tag boundary.
var htmlTagRE = regexp.MustCompile(`<[^>]*>`)

// blockTagRE matches a tag that opens or closes a block (a list item, a paragraph, a line
// break). It becomes a line break rather than a space, so a matcher that needs a list
// boundary ("Zapier</li><li>Make") can tell it from two words an inline tag split.
var blockTagRE = regexp.MustCompile(`(?i)</?(?:li|p|br|div|ul|ol|tr|td|th|h[1-6])\b[^>]*>`)

// urlRE matches an absolute URL — a scheme-prefixed or bare "www." link — up to the
// next whitespace. Descriptions embed apply-links whose host and path segments
// tokenize into skill aliases: the ".html" in "about-us.html", a ".php" query. Those
// name a location, not a tech requirement, so URLs are dropped before matching (after
// HTML tags, so hrefs inside <a …> are already gone and only visible link text remains).
var urlRE = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)

// notASkillRE matches phrases that spell a skill alias without asking for the skill.
// AI-training gigs (screen-record your real work so a model can learn from it) say what
// the recordings are for — "help teach AI systems", "shape how AI learns" — and ask the
// contributor to "grant Screen Recording and Accessibility permissions" to the recorder:
// a macOS settings toggle, not web accessibility. Read as skills, every such posting
// carried ai and accessibility whatever its craft. The skill named as a requirement
// ("AI tools", "accessibility standards", "WCAG") is left alone, and so is "train AI
// models": that is the duty of an ML engineer as often as the pitch of a gig.
var notASkillRE = regexp.MustCompile(`(?i)\baccessibility\s+permissions?\b` +
	`|\bhelps?\s+teach\s+(?:the\s+)?(?:ai|artificial intelligence)\s+(?:systems?|models?)\b` +
	`|\bshape\s+how\s+(?:ai|artificial intelligence)\s+learns\b`)

// decodedSpacing turns the decoded characters that must not survive stripMarkup into spaces.
var decodedSpacing = strings.NewReplacer("<", " ", ">", " ", "\u00a0", " ")

// stripMarkup drops HTML tags, URLs, phrases that only spell a skill (notASkillRE) and
// currency amounts from raw description text, replacing each with a space (a block tag with a line break, not empty) to preserve word boundaries so
// "<b>Go</b>Engineer" cannot fuse and a URL's segments cannot tokenize into skill
// aliases. Used by both the case-preserved acronym pass and normalize.
//
// A description's text is entity-escaped, so "GD&amp;T" spells the gd&t alias only once
// decoded. Entities are decoded after the tags are dropped, and a decoded "<" or ">"
// becomes a space: an escaped "&lt;3kg" is text, and Parse strips the same text twice
// (maskIndustrialAPI, then normalize), so a bracket left in would open a tag on the
// second pass and swallow what follows. No alias spells a bracket. A no-break space
// becomes a plain one so it still separates words.
func stripMarkup(text string) string {
	text = html.UnescapeString(htmlTagRE.ReplaceAllString(blockTagRE.ReplaceAllString(text, "\n"), " "))
	text = urlRE.ReplaceAllString(decodedSpacing.Replace(text), " ")
	return stripCurrencyAmounts(notASkillRE.ReplaceAllString(text, " "))
}
