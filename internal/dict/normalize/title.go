package normalize

import (
	"html"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// htmlCode matches one complete HTML character code. A code without its semicolon stays as it
// is: decoding "HR &paralegal" would turn "&para" into a pilcrow.
var htmlCode = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)

// DecodeText turns the HTML codes a source left in a plain-text field ("R&amp;D Manager",
// "&#x27;s-Hertogenbosch") into the characters they stand for, and the no-break spaces among
// them into plain ones. Such a field is stored, indexed and shown as it is, so nothing later
// would decode it.
func DecodeText(s string) string {
	decoded := s
	for range 2 { // some feeds encode twice: "R&amp;amp;D"
		decoded = htmlCode.ReplaceAllStringFunc(decoded, decodeCode)
	}
	if decoded == s {
		return s
	}
	return strings.Join(strings.Fields(decoded), " ")
}

// decodeCode returns the character a code stands for, and an unknown code as it is. Of an unknown
// name html.UnescapeString would still decode a known beginning: "&ltd;" would become "<d;".
func decodeCode(code string) string {
	if code == "&Amp;" { // WhatJobs capitalises every word of a name, the code included
		return "&"
	}
	if c := html.UnescapeString(code); c == ";" || !strings.HasSuffix(c, ";") {
		return c
	}
	return code
}

// CleanTitle removes the invisible format characters (Unicode category Cf) a source leaves
// inside a job title: the soft hyphen U+00AD, zero-width joiners, the byte-order mark. Each
// splits a word for a matcher that reads word boundaries. The zero-width space is the
// exception: it separates words, so it becomes a space. Visible text is returned unchanged.
func CleanTitle(s string) string {
	if !strings.ContainsFunc(s, isFormat) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == '\u200b' {
			// A zero-width space marks a break BETWEEN words, so it stays a boundary.
			return ' '
		}
		if isFormat(r) {
			return -1
		}
		return r
	}, s)
}

func isFormat(r rune) bool { return unicode.Is(unicode.Cf, r) }
