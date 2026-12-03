package skilltag

import (
	"slices"
	"testing"
)

// An AI-training gig names AI and Accessibility only to say what the recordings are for and
// which macOS permission the recorder needs; neither is a skill it asks for. The same words
// written as a requirement still tag.
func TestParse_GigBoilerplateIsNotASkill(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		want   []string
		absent []string
	}{
		{"recording gig",
			"Record an hour of real work in Figma and Photoshop. Your recordings help teach AI systems how skilled professionals actually use business software. Install our recording app and grant it Screen Recording and Accessibility permissions. A chance to shape how AI learns to use professional software.",
			[]string{"figma", "photoshop"}, []string{"ai", "accessibility"}},
		{"accessibility as a requirement",
			"Design screens in Figma that meet accessibility standards (WCAG 2.1).",
			[]string{"accessibility", "figma"}, nil},
		{"ai as a requirement",
			"Build features with Python and AI tools; you will train AI models on our data.",
			[]string{"ai", "python"}, nil},
		{"explaining how ai is trained",
			"Python engineer: explain how AI is trained and evaluated.",
			[]string{"ai", "python"}, nil},
		{"teaching ai models as the job",
			"Python engineer: you will teach AI models to classify images.",
			[]string{"ai", "python"}, nil},
		{"explaining how ai learns",
			"Python engineer: explain how AI learns from data.",
			[]string{"ai", "python"}, nil},
	}
	for _, c := range cases {
		got := Parse(c.in)
		for _, w := range c.want {
			if !slices.Contains(got, w) {
				t.Errorf("%s: %v lacks %q", c.name, got, w)
			}
		}
		for _, a := range c.absent {
			if slices.Contains(got, a) {
				t.Errorf("%s: %v carries %q", c.name, got, a)
			}
		}
	}
}
