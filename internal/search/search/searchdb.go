package search

import (
	"os"
	"slices"
	"strings"
	"unicode"
)

// SearchDBEnabled reports whether the Meilisearch-compatible endpoint is the
// SearchDB bridge and supports its request extensions.
func SearchDBEnabled() bool {
	return os.Getenv("FREEHIRE_SEARCHDB") == "1"
}

// maxSearchDBTerms is how many required terms SearchDB reads in one alternative. A quoted
// phrase is one term, and exclusions have a limit of their own.
const maxSearchDBTerms = 10

// Translate FreeHire operators after parsing OR and title: so quoted OR stays literal.
// Each quoted word is required, but the words may occur in any order. Keep negative
// phrases intact and leave the standalone engine's phrase syntax unchanged.
func parseJobQuery(q string, prefix bool) ([]Alternative, error) {
	alts, err := ParseQuery(q)
	if err != nil || !SearchDBEnabled() {
		return alts, err
	}
	for i, alt := range alts {
		text := alt.Text
		if strings.TrimSpace(text) == "*" {
			return []Alternative{{Text: "*"}}, nil
		}
		if prefix {
			text = strings.TrimRightFunc(text, unicode.IsSpace)
		}
		if strings.Contains(text, `"`) {
			room := maxSearchDBTerms - requiredTerms(text)
			parts := strings.Split(text, `"`)
			for j := 1; j+1 < len(parts); j += 2 {
				words := strings.Fields(parts[j])
				// A group that does not fit stays a phrase: its words must then be next to
				// each other, but none of them is lost past the limit.
				if strings.HasSuffix(parts[j-1], "-") || len(words)-1 > room {
					continue
				}
				room -= len(words) - 1
				parts[j] = strings.Join(words, `" "`)
			}
			text = strings.Join(parts, `"`)
		}
		alts[i].Text = text
	}
	return alts, nil
}

// requiredTerms counts the words and quoted phrases of text that are not excluded.
func requiredTerms(text string) int {
	n := 0
	for _, tok := range splitOutsideQuotes(text) {
		if !strings.HasPrefix(tok, "-") {
			n++
		}
	}
	return n
}

// SearchDB options occupy standalone filter clauses. Visit each filter shape
// supported by AndFragment, including a reduced facet or region filter.
func hasSearchDBOptions(filter any) bool {
	switch f := filter.(type) {
	case string:
		return strings.HasPrefix(strings.TrimSpace(f), "__searchdb_")
	case []string:
		return slices.ContainsFunc(f, func(s string) bool { return hasSearchDBOptions(s) })
	case [][]string:
		return slices.ContainsFunc(f, func(group []string) bool { return hasSearchDBOptions(group) })
	case []any:
		return slices.ContainsFunc(f, hasSearchDBOptions)
	}
	return false
}
