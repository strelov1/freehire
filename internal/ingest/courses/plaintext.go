package courses

import (
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// markdown is what Coursera's descriptions write into their plain text, and what each
// piece reads as. Applied in order, before the lines are joined.
var markdown = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`\\[nrt]`), "\n"},                                     // a written-out \n
	{regexp.MustCompile(`\[([^\]\n]*)\]\((?:[^()\s]|\([^()\s]*\))*\)`), "$1"}, // [text](url)
	{regexp.MustCompile(`\*{2,}|_{2,}`), ""},                                  // bold and rules
	{regexp.MustCompile(`(^|[\s(])\*([^*\s](?:[^*\n]*[^*\s])?)\*`), "$1$2"},   // *emphasis*
	{regexp.MustCompile("`([^`\n]+)`"), "$1"},                                 // `code`
	{regexp.MustCompile(`(?m)^[ \t]*(?:#{1,6}|[*+-])[ \t]+`), ""},             // headings, bullets
}

// plainText is a description as one line of plain text.
func plainText(s string) string {
	for _, m := range markdown {
		s = m.re.ReplaceAllString(s, m.with)
	}
	return strings.Join(strings.Fields(s), " ")
}
