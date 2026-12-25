package events

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormTitleMatchesAcrossSources(t *testing.T) {
	same := [][2]string{
		{"HackMIT 2026", "HackMIT"},
		{"Hack Canada 2027", "Hack Canada"},
		{"TreeHacks '27", "treehacks"},
	}
	for _, p := range same {
		if NormTitle(p[0]) != NormTitle(p[1]) {
			t.Errorf("%q and %q differ: %q vs %q", p[0], p[1], NormTitle(p[0]), NormTitle(p[1]))
		}
	}
	if NormTitle("HackMIT") == NormTitle("HackNY") {
		t.Error("different events must not meet")
	}
}

func TestSlugIsStableAndDistinct(t *testing.T) {
	a := Slug("devpost", "1", "Hack Canada 2027")
	if a != Slug("devpost", "1", "Hack Canada 2027") {
		t.Fatal("slug must be stable")
	}
	if a == Slug("mlh", "1", "Hack Canada 2027") {
		t.Error("two sources' events with one title must not collide")
	}
	if !strings.HasPrefix(a, "hack-canada-2027-") {
		t.Errorf("slug %q", a)
	}
	if s := Slug("x", "1", strings.Repeat("long title ", 20)); len(s) > maxSlugBase+9 {
		t.Errorf("slug too long: %d", len(s))
	}
	if s := Slug("x", "1", "!!!"); !strings.HasPrefix(s, "event-") {
		t.Errorf("untitled slug %q", s)
	}
}

func TestPrize(t *testing.T) {
	cases := []struct {
		in   string
		text string
		usd  int64
	}{
		{"$<span data-currency-value>120,000</span>", "$120,000", 120000},
		{"€ 5,000", "€ 5,000", 0},
		{"", "", 0},
		{"$0", "", 0},
	}
	for _, c := range cases {
		text, usd := Prize(c.in)
		got := int64(0)
		if usd != nil {
			got = *usd
		}
		if text != c.text || got != c.usd {
			t.Errorf("%q: got %q %d", c.in, text, got)
		}
	}
}

// A long run with no space is cut on a character boundary, whatever byte the limit lands on.
func TestSummarizeKeepsUTF8Valid(t *testing.T) {
	for _, lead := range []string{"", "a", "ab"} {
		s := Summarize(lead + strings.Repeat("漢", 300))
		if !utf8.ValidString(s) || !strings.HasSuffix(s, "…") {
			t.Errorf("lead %q: invalid or uncut summary (%d bytes)", lead, len(s))
		}
	}
}

func TestSummarizeCutsAtAWord(t *testing.T) {
	s := Summarize("<p>" + strings.Repeat("word ", 300) + "</p>")
	if len(s) > maxSummary+len("…") || !strings.HasSuffix(s, "word…") {
		t.Errorf("summary %d bytes: %q", len(s), s[len(s)-20:])
	}
}
