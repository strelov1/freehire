package normalize

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// DropMarks decomposes s and removes the combining marks, so "híbrida" reads "hibrida" and
// "días" reads "dias". The result stays decomposed. A letter Unicode does not decompose
// ("ł", "đ", "ı") is kept, so a caller that wants it folded replaces it itself.
func DropMarks(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
