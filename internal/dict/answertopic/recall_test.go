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
