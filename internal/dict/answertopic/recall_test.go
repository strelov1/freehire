package answertopic

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

func TestRecallable_RefusesWorkAuthorizationOnly(t *testing.T) {
	refused := []string{
		"Are you authorized to work in the country in which this position is located?",
		"Do you have the right to work in the UK?",
		"Will you now or in the future require visa sponsorship?",
		"Are you eligible to work as an independent contractor in your current country of residence?",
		"Are you authorised to work in the UK?",
		"Do you hold a valid work permit for Germany?",
		"Are you legally entitled to work in Australia?",
	}
	for _, q := range refused {
		if Recallable(q) {
			t.Errorf("Recallable(%q) = true, want a work-authorization question refused", q)
		}
	}
	allowed := []string{"What is your desired salary?", "Gender", "Have you interviewed with us before?"}
	for _, q := range allowed {
		if !Recallable(q) {
			t.Errorf("Recallable(%q) = false, want it recalled", q)
		}
	}
}

// The review screen decides from its own copy of the list whether to offer an input. A term
// missing there asks the candidate for an answer the server never reads.
func TestWorkAuthorizationTermsMatchTheReviewScreen(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", "lib", "answerBank.ts"))
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`const WORK_AUTHORIZATION_TERMS = \[([^\]]*)\]`).FindSubmatch(src)
	if list == nil {
		t.Fatal("WORK_AUTHORIZATION_TERMS not found in web/src/lib/answerBank.ts")
	}
	var screen []string
	for _, term := range regexp.MustCompile(`'([^']*)'`).FindAllSubmatch(list[1], -1) {
		screen = append(screen, string(term[1]))
	}
	if !slices.Equal(screen, workAuthorizationTerms) {
		t.Errorf("web WORK_AUTHORIZATION_TERMS = %q, want %q", screen, workAuthorizationTerms)
	}
}
