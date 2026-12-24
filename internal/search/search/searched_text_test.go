package search

import (
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
)

// A skill named past the searched cut is still tagged, so `q` has to find the posting by it.
func TestFromJob_SearchesTaggedSkillsPastTheCut(t *testing.T) {
	filler := strings.Repeat("alpha beta ", 400) // ~4400 runes, past the cut
	tests := []struct {
		name        string
		description string
		skills      []string
		want        []string // lines after the kept text, in order
	}{
		{"named past the cut", filler + "Python and Kubernetes.", []string{"kubernetes", "python"}, []string{"Kubernetes", "K8s", "Python"}},
		{"already in the kept text", "We use python daily. " + filler, []string{"python"}, nil},
		{"every word of the name is in the kept text", "Analysis of any cause at its root. " + filler, []string{"root-cause-analysis"}, nil},
		{"another spelling in the kept text", "Runs on k8s. " + filler, []string{"kubernetes"}, []string{"Kubernetes"}},
		{"a word that only contains the name", "Going javascripting. " + filler, []string{"javascript"}, []string{"JavaScript"}},
		{"no skills", filler, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := FromJob(db.Job{ID: 1, Title: "Engineer", Description: tt.description, Skills: tt.skills}, "")
			if err != nil {
				t.Fatalf("FromJob: %v", err)
			}
			kept := truncateRunes(stripToPlainText(tt.description), maxSearchedDescriptionRunes)
			want := strings.Join(append([]string{kept}, tt.want...), "\n")
			if doc.DescriptionText != want {
				t.Errorf("description_text ends with %q, want %q",
					strings.TrimPrefix(doc.DescriptionText, kept), strings.TrimPrefix(want, kept))
			}
			if strings.Contains(doc.Description, "K8s") {
				t.Errorf("the displayed description carries a search-only name: %q", doc.Description)
			}
		})
	}
}
