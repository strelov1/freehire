package skilltag

import (
	"slices"
	"testing"
)

func TestParse_LanguageWorkTitle(t *testing.T) {
	for _, tc := range []struct {
		title string
		want  []string
	}{
		{"Audio Transcription Adjudicator - Spanish (Spain)", []string{"audio-transcription", "spanish"}},
		{"Linguistic QA Specialist - Tamil", []string{"linguistic-qa", "tamil"}},
		{"AI Annotator", []string{"data-annotation"}},
		{"Native Thai Speaker", []string{"thai"}},
	} {
		got := Parse("", WithJobTitle(tc.title))
		for _, w := range tc.want {
			if !slices.Contains(got, w) {
				t.Errorf("Parse(title %q) = %v, want %s", tc.title, got, w)
			}
		}
	}
}

func TestParse_LanguageNameInTitleAloneIsNoSkill(t *testing.T) {
	// A bare language can name a market or a team, not working fluency.
	for _, title := range []string{"Account Executive - Spanish Market", "Software Engineer - Spanish (Spain)"} {
		if got := Parse("", WithJobTitle(title)); slices.Contains(got, "spanish") {
			t.Errorf("Parse(title %q) = %v, must not contain spanish", title, got)
		}
	}
}
