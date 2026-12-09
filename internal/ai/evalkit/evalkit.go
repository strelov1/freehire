// Package evalkit is the scoring and reporting half of the golden-set evals for the
// model-backed features. A feature keeps its own cases and fixtures; this package only
// scores a field (exact match for an enum, set overlap for a list) and formats the
// per-case and total result, so every feature's eval reads the same. It makes no model
// calls and is imported by tests only.
package evalkit

import (
	"fmt"
	"slices"
	"strings"
)

// Exact scores 1 when got equals want (ignoring case and surrounding space), else 0.
func Exact(want, got string) float64 {
	if norm(want) == norm(got) {
		return 1
	}
	return 0
}

// Set scores the overlap of two lists as an F1 over their distinct members, ignoring
// case, space and order: 1 for identical sets, 0 for disjoint ones. Two empty lists
// agree (1); one empty against a non-empty list is 0.
func Set(want, got []string) float64 {
	w, g := distinct(want), distinct(got)
	if len(w) == 0 && len(g) == 0 {
		return 1
	}
	hit := 0
	for _, v := range g {
		if slices.Contains(w, v) {
			hit++
		}
	}
	if hit == 0 {
		return 0
	}
	precision, recall := float64(hit)/float64(len(g)), float64(hit)/float64(len(w))
	return 2 * precision * recall / (precision + recall)
}

// Case is the score of one golden case: the score of every field its expectation names.
type Case struct {
	Name   string
	Fields []Field
}

// Field is one scored field of a case.
type Field struct {
	Name  string
	Score float64
}

// Add records a field's score.
func (c *Case) Add(name string, score float64) {
	c.Fields = append(c.Fields, Field{Name: name, Score: score})
}

// Score is the mean of the case's field scores; a case that scored nothing is 0, so a
// case whose expectations were all dropped cannot pass by being empty.
func (c Case) Score() float64 {
	if len(c.Fields) == 0 {
		return 0
	}
	var sum float64
	for _, f := range c.Fields {
		sum += f.Score
	}
	return sum / float64(len(c.Fields))
}

// Misses lists the fields that scored below 1, as "name=0.50".
func (c Case) Misses() []string {
	var out []string
	for _, f := range c.Fields {
		if f.Score < 1 {
			out = append(out, fmt.Sprintf("%s=%.2f", f.Name, f.Score))
		}
	}
	return out
}

// Total is the mean case score.
func Total(cases []Case) float64 {
	if len(cases) == 0 {
		return 0
	}
	var sum float64
	for _, c := range cases {
		sum += c.Score()
	}
	return sum / float64(len(cases))
}

// Format renders one line per case, the fields that missed, and the total.
func Format(title string, cases []Case) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", title)
	for _, c := range cases {
		fmt.Fprintf(&b, "  %-34s %.3f", c.Name, c.Score())
		if m := c.Misses(); len(m) > 0 {
			fmt.Fprintf(&b, "  miss: %s", strings.Join(m, " "))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "  %-34s %.3f  (%d cases)\n", "TOTAL", Total(cases), len(cases))
	return b.String()
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func distinct(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = norm(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
