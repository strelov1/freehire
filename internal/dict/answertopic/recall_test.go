package answertopic

import "testing"

func TestRecallable_RefusesWorkAuthorizationOnly(t *testing.T) {
	refused := []string{
		"Are you authorized to work in the country in which this position is located?",
		"Do you have the right to work in the UK?",
		"Will you now or in the future require visa sponsorship?",
		"Are you eligible to work as an independent contractor in your current country of residence?",
		"Are you authorised to work in the UK?",
		"Do you hold a valid work permit for Germany?",
		"Are you legally entitled to work in Australia?",
		"Are you legally allowed to work in the country where this job is located?",
		"Are you able to legally work in the United States without restrictions?",
		"Are you allowed to work here?",
		"Working Rights",
		"Do you require immigration support either now OR in the future?",
		"What is your current right-to-work status?",
	}
	for _, q := range refused {
		if Recallable(q) {
			t.Errorf("Recallable(%q) = true, want a work-authorization question refused", q)
		}
	}
	allowed := []string{"What is your desired salary?", "Gender", "Have you interviewed with us before?",
		"Do you have an active non-compete that might prevent you from being permitted to work with Axogen?",
		"Do you have an active non-compete that might prevent you from being allowed to work with Axogen?",
		"What is your immigration status for the Cayman Islands?",
		"How many years of experience do you have in immigration law?", "Are you a U.S. citizen?"}
	for _, q := range allowed {
		if !Recallable(q) {
			t.Errorf("Recallable(%q) = false, want it recalled", q)
		}
	}
}

func TestForPosting(t *testing.T) {
	const question = "Are you authorized to work in the offer location?"
	seven, ok := ForPosting(7, question)
	if !ok {
		t.Fatal("ForPosting refused a readable question")
	}
	if eight, _ := ForPosting(8, question); eight == seven {
		t.Errorf("two postings share %q", seven)
	}
	if plain, _ := Of(question); plain == seven {
		t.Errorf("a posting's key %q is also the everywhere topic", seven)
	}
	// Spelling noise is folded as it is for a topic.
	if same, _ := ForPosting(7, "  are you AUTHORIZED to work in the offer location "); same != seven {
		t.Errorf("same question keyed %q and %q", same, seven)
	}
	for _, refused := range []struct {
		job      int64
		question string
	}{{0, question}, {7, "???"}} {
		if key, ok := ForPosting(refused.job, refused.question); ok {
			t.Errorf("ForPosting(%d, %q) = %q, want refused", refused.job, refused.question, key)
		}
	}
}

func TestPostingOf(t *testing.T) {
	key, _ := ForPosting(42, "Are you willing to relocate?")
	if job, ok := PostingOf(key); !ok || job != 42 {
		t.Errorf("PostingOf(%q) = %d, %v; want 42", key, job, ok)
	}
	// A general topic is never read as a posting's key, even one that mentions a posting.
	general, _ := Of("Posting: 42, why us?")
	for _, topic := range []string{general, "relocation", "", "posting:", "posting:x:why us", "posting:0:why us"} {
		if job, ok := PostingOf(topic); ok {
			t.Errorf("PostingOf(%q) = %d, want refused", topic, job)
		}
	}
}
