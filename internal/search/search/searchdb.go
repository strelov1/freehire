package search

import (
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/dict/skillvec"
)

// SearchDBEnabled reports whether the Meilisearch-compatible endpoint is the
// SearchDB bridge and supports its request extensions.
func SearchDBEnabled() bool {
	return os.Getenv("FREEHIRE_SEARCHDB") == "1"
}

// Translate FreeHire operators after parsing OR and title: so quoted OR stays literal.
// Each quoted word is required, but the words may occur in any order. SearchDB reads 32
// quoted or excluded terms besides ten others, so a group needs no limit here. Keep negative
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
			parts := strings.Split(text, `"`)
			for j := 1; j+1 < len(parts); j += 2 {
				if strings.HasSuffix(parts[j-1], "-") {
					continue
				}
				parts[j] = strings.Join(strings.Fields(parts[j]), `" "`)
			}
			text = strings.Join(parts, `"`)
		}
		alts[i].Text = text
	}
	return alts, nil
}

// withSearchDBSkills names the skills of a profile vector beside it. SearchDB reads a position with
// the registry it was started with, and refuses a profile with a skill that was added since.
func withSearchDBSkills(filter any, profile []float32) any {
	if !SearchDBEnabled() || len(profile) == 0 || hasSearchDBOption(filter, "skills") {
		return filter
	}
	return AndFragment(filter, Eq("__searchdb_skills", strings.Join(skillvec.Skills(profile), ",")))
}

// SearchDB options occupy standalone filter clauses. Visit each filter shape
// supported by AndFragment, including a reduced facet or region filter.
func hasSearchDBOptions(filter any) bool { return hasSearchDBOption(filter, "") }

// hasSearchDBOption looks for the options whose name starts with prefix.
func hasSearchDBOption(filter any, prefix string) bool {
	switch f := filter.(type) {
	case string:
		return strings.HasPrefix(strings.TrimSpace(f), "__searchdb_"+prefix)
	case []string:
		return slices.ContainsFunc(f, func(s string) bool { return hasSearchDBOption(s, prefix) })
	case [][]string:
		return slices.ContainsFunc(f, func(group []string) bool { return hasSearchDBOption(group, prefix) })
	case []any:
		return slices.ContainsFunc(f, func(part any) bool { return hasSearchDBOption(part, prefix) })
	}
	return false
}
