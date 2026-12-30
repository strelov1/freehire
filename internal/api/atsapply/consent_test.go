package atsapply

import (
	"testing"

	"github.com/strelov1/freehire/internal/api/candidateprofile"
	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

func opts(labels ...string) []applyform.Option {
	out := make([]applyform.Option, len(labels))
	for i, l := range labels {
		out[i] = applyform.Option{Label: l, Value: "v" + string(rune('0'+i))}
	}
	return out
}

// The candidate's standing consent travels the same road every other screening fact does:
// candidateprofile projects it, Resolve reads it. A key that drifted between the two would
// park every one of these forms again, which is what this test exists to catch.
func TestResolve_StandingConsentAnswersWorkablesGDPRField(t *testing.T) {
	consented := candidateprofile.Profile{PrivacyConsent: "yes"}
	gdpr := []MergedField{{ID: "gdpr", Kind: "checkbox_group", Required: true}}

	plan := Resolve(gdpr, consented.FieldsWithBankedAnswers(), false)

	if !plan.FullyResolved() {
		t.Fatalf("unmapped = %+v, want the gdpr box ticked from the standing consent", plan.Unmapped)
	}
	if plan.Fields[0].Value != "yes" {
		t.Errorf("value = %q, want yes", plan.Fields[0].Value)
	}
}

// Without the consent the field parks exactly as before — agreeing to a third party's terms
// is the candidate's act, and nothing here assumes it.
func TestResolve_NoStandingConsentStillParks(t *testing.T) {
	gdpr := []MergedField{{ID: "gdpr", Kind: "checkbox_group", Required: true}}

	plan := Resolve(gdpr, candidateprofile.Profile{}.FieldsWithBankedAnswers(), false)

	if plan.FullyResolved() {
		t.Fatalf("fields = %+v, want the consent to park for a candidate who has not granted it", plan.Fields)
	}
}

// Labels measured on the captured forms of 2026-10-25, each a condition of applying.
func TestPrivacyConsent_RecognisesTheConditionOfApplying(t *testing.T) {
	for _, label := range []string{
		"Capco Job Candidate Privacy Notice Acknowledgement",
		"GDPR Notification",
		"Please acknowledge that you have read and agree to our Privacy Policy.",
		"I acknowledge and agree to the processing of my personal data in accordance with Okta's privacy policy",
		"Do you consent to Brex processing your personal information for the purpose of assessing your candidacy?",
		"Declaro que li e concordo com o Aviso de Privacidade e estou ciente de que meus dados pessoais serão coletados",
		"Ik heb de privacyverklaring van VolkerWessels gelezen en begrijp hoe mijn persoonsgegevens worden verwerkt.",
		"Processing of Personal Data",
	} {
		if !isPrivacyConsentField(MergedField{ID: "q", Label: label, Kind: "select", Required: true}) {
			t.Errorf("isPrivacyConsentField(%q) = false, want true", label)
		}
	}
}

// Privacy-worded fields on the same pages that are NOT the condition of applying. Agreeing
// to any of them on the candidate's behalf would sign them up for something they never
// asked for, or disclose something that is theirs alone.
func TestPrivacyConsent_LeavesOptInsAndDisclosuresAlone(t *testing.T) {
	for _, label := range []string{
		"Yes, TSMG can contact me about future job opportunities for up to 10 yearsPrivacy policy",
		"I consent to my personal data being stored and used for consideration in future job openings within WPP Media.",
		"I hereby consent to receive text messages from Encora subject to the terms of Encora's Privacy Policy.",
		"SMS Consent: Do you agree to receive mobile messages from us? Reply STOP to opt-out. Privacy policy applies.",
		"You can choose to receive recruitment marketing communications from us under our privacy notice.",
		"Do you have any agreement with your current employer (such as a non-disclosure/confidentiality agreement)?",
		"I consent to the processing of my personal data regarding my ethnic origin for diversity monitoring.",
	} {
		if isPrivacyConsentField(MergedField{ID: "q", Label: label, Kind: "select", Required: true}) {
			t.Errorf("isPrivacyConsentField(%q) = true, want false", label)
		}
	}
}

// A survey consent, keeping the data for other vacancies and a page box that also accepts
// terms of use are the candidate's own to give, whatever privacy wording sits beside them.
func TestPrivacyConsent_LeavesSurveysAndTermsToTheCandidate(t *testing.T) {
	for _, f := range []MergedField{
		{ID: "gdpr_demographic_data_consent_given", Label: "I consent to Acme processing my answers as described in the Privacy Policy."},
		{ID: "q", Label: "I consent to the processing of my personal data in the candidate experience survey."},
		{ID: "q", Label: "Ich willige ein, dass meine personenbezogenen Daten aus der demografischen Befragung verarbeitet werden."},
		{ID: "q", Label: "J'accepte le traitement des données personnelles de l'étude démographique."},
		{ID: "q", Label: "I consent to Acme storing my personal data for two years to offer me other vacancies."},
		{ID: "candidate.agreements.0.consent", Label: "I accept the Terms of Use. See also our privacy statement."},
		{ID: "gdpr_consent_given", Label: "I agree to the Terms and Conditions and the privacy policy."},
		// What no list of openings and talent pools keeps up with, on a box only the page draws.
		{ID: "candidate.agreements.0.consent", Label: "Keep my personal data to consider me for other suitable vacancies."},
		{ID: "candidate.agreements.0.consent", Label: "Ik ga akkoord met het bewaren van mijn persoonsgegevens voor andere vacatures."},
		{ID: "candidate.agreements.0.consent", Label: "I agree to Acme's Terms and Privacy Policy."},
		{ID: "candidate.agreements.0.consent", Label: "J'accepte les conditions générales d'utilisation et la politique de confidentialité."},
		{ID: "candidate.agreements.0.consent", Label: "Ich akzeptiere die AGB und die Datenschutzerklärung."},
	} {
		f.Kind, f.Required = "checkbox_group", true
		if isPrivacyConsentField(f) {
			t.Errorf("isPrivacyConsentField(%q) = true, want false", f.Label)
		}
	}
}

// A platform's own combined box, the most common one on captured forms, stays as it was.
func TestPrivacyConsent_KeepsAPlatformsCombinedBox(t *testing.T) {
	f := MergedField{ID: "terms_and_condition", Kind: "checkbox_group", Required: true,
		Label: "I agree to the terms and conditions & privacy policy"}
	if !isPrivacyConsentField(f) {
		t.Errorf("isPrivacyConsentField(%q) = false, want true", f.Label)
	}
}

// A consent box is none of the standard questions, whatever its legal text mentions, so what
// the candidate answered for this application is used instead of being asked again forever. Its
// words are the employer's and another employer may use the same ones, so a yes given anywhere
// else ticks nothing.
func TestResolve_AConsentBoxTakesOnlyThisApplicationsYes(t *testing.T) {
	for _, label := range []string{
		"I agree to Acme processing my personal data. Questions go to our Data Protection Officer.",
		"I consent to Acme processing my survey answers on race, ethnicity and gender.",
		"J'accepte les termes et conditions.",
	} {
		box := MergedField{ID: "gdpr_demographic_data_consent_given", Kind: "checkbox_group", Required: true, Label: label}
		shared, ok := answertopic.Of(label)
		if !ok {
			t.Fatalf("no topic for %q", label)
		}
		elsewhere := map[string]string{
			bankAnswerKeyPrefix + shared:  "yes",
			postingAnswerKey(t, 8, label): "Yes",
		}
		if plan := Resolve([]MergedField{box}, elsewhere, false, Facts{JobID: 7}); len(plan.Fields) != 0 {
			t.Errorf("plan for %q = %+v, want the box asked about this application", label, plan)
		}
		plan := Resolve([]MergedField{box}, map[string]string{postingAnswerKey(t, 7, label): "Yes"}, false, Facts{JobID: 7})
		if len(plan.Fields) != 1 || plan.Fields[0].Value != "Yes" {
			t.Errorf("plan for %q = %+v, want this application's yes", label, plan)
		}
	}
}

// Their no for this application is not overruled by the standing consent.
func TestResolve_AConsentBoxTheyRefusedStaysUnticked(t *testing.T) {
	const label = "I agree to Acme processing my personal data."
	box := MergedField{ID: "candidate.agreements.0.consent", Kind: "checkbox_group", Required: true, Label: label}
	answers := map[string]string{privacyConsentKey: "yes", postingAnswerKey(t, 7, label): "No"}
	if plan := Resolve([]MergedField{box}, answers, false, Facts{JobID: 7}); len(plan.Fields) != 0 {
		t.Errorf("plan = %+v, want the refused box left unticked", plan)
	}
}

// The question carries what a saved answer cannot do for it, for the chat to act on.
func TestPreviewAnswers_MarksConsentBoxesAndUploads(t *testing.T) {
	preview := PreviewAnswers([]MergedField{
		{ID: "gdpr_consent_given", Kind: "checkbox_group", Required: true, Label: "I agree to the terms."},
		{ID: "cover_letter", Kind: "file", Required: true, Label: "Cover letter"},
	}, map[string]string{}, true, Facts{JobID: 7})
	want := []autoapply.AnswerLimits{{ThisApplicationOnly: true}, {NeedsFile: true}}
	if len(preview.Pending) != len(want) {
		t.Fatalf("pending = %+v, want %d questions", preview.Pending, len(want))
	}
	for i, q := range preview.Pending {
		if q.AnswerLimits != want[i] {
			t.Errorf("%q: limits = %+v, want %+v", q.Label, q.AnswerLimits, want[i])
		}
	}
}

// Nothing but the candidate's own answer fills a consent box, whatever fact a word of its
// legal text points at.
func TestResolve_AConsentBoxTakesNoFact(t *testing.T) {
	box := MergedField{ID: "candidate.agreements.0.consent", Kind: "checkbox_group", Required: true,
		Label: "Acme is based in Lisbon. I agree to its processing of my personal data."}
	plan := Resolve([]MergedField{box}, map[string]string{"location": "Porto, Portugal"}, false)
	if len(plan.Fields) != 0 || len(plan.Unmapped) != 1 {
		t.Errorf("plan = %+v, want the box left to the candidate", plan)
	}
}

// Only a yes ticks a consent box, and only one the candidate gave to text they could read: a
// box with no label is keyed by its id, which every employer shares.
func TestResolve_AConsentBoxTakesOnlyAReadableYes(t *testing.T) {
	const label = "I agree to Acme processing my personal data."
	topic, _ := answertopic.Of(label)
	for _, c := range []struct {
		name    string
		box     MergedField
		answers map[string]string
	}{
		{"a banked no", MergedField{ID: "gdpr_consent_given", Label: label},
			map[string]string{bankAnswerKeyPrefix + topic: "No"}},
		{"no label", MergedField{ID: "gdpr_consent_given", Options: []applyform.Option{{Label: "1", Value: "1"}}},
			map[string]string{"topic:gdpr consent given": "yes"}},
	} {
		c.box.Kind, c.box.Required = "checkbox_group", true
		if plan := Resolve([]MergedField{c.box}, c.answers, false); len(plan.Fields) != 0 {
			t.Errorf("%s: plan = %+v, want the box left to the candidate", c.name, plan)
		}
	}
}

// Wording the bank never recalls everywhere ("authorise") is answered for the one posting.
func TestResolve_AConsentBoxTakesTheAnswerForThisPosting(t *testing.T) {
	box := MergedField{ID: "gdpr_consent_given", Kind: "checkbox_group", Required: true,
		Label: "I authorise Acme to process my personal data."}
	topic, _ := answertopic.ForPosting(7, box.Label)
	plan := Resolve([]MergedField{box}, map[string]string{bankAnswerKeyPrefix + topic: "Yes"}, false, Facts{JobID: 7})
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "Yes" {
		t.Errorf("plan = %+v, want the box ticked from this posting's answer", plan)
	}
}

// A text field naming the privacy policy is asking for something other than agreement.
func TestPrivacyConsent_OnlyCheckboxesAndSelects(t *testing.T) {
	if isPrivacyConsentField(MergedField{ID: "q", Label: "Privacy Policy", Kind: "text", Required: true}) {
		t.Error("a text field qualified as a consent")
	}
}

func TestAffirmativeOption(t *testing.T) {
	cases := []struct {
		name   string
		field  MergedField
		want   string
		wantOK bool
	}{
		{"no options takes yes", MergedField{Kind: "checkbox_group"}, "yes", true},
		{"a lone checkbox takes its option", MergedField{Kind: "checkbox_group", Options: opts("1")}, "v0", true},
		{"acknowledge", MergedField{Kind: "select", Options: opts("I acknowledge")}, "v0", true},
		{"yes beside no", MergedField{Kind: "select", Options: opts("Yes", "No")}, "v0", true},
		{"agree beside do not agree", MergedField{Kind: "select", Options: opts("I do not agree", "I agree")}, "v1", true},
		{"portuguese", MergedField{Kind: "select", Options: opts("Sim", "Não")}, "v0", true},
		{"two agreeing options park", MergedField{Kind: "select", Options: opts("Yes", "I agree")}, "", false},
		{"a lone checkbox that refuses parks", MergedField{Kind: "checkbox_group", Options: opts("I do not agree")}, "", false},
		{"a select with no options parks", MergedField{Kind: "select"}, "", false},
		{"no agreeing option parks", MergedField{Kind: "select", Options: opts("동의합니다", "동의하지 않습니다")}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := affirmativeOption(c.field)
			if ok != c.wantOK || (ok && got != c.want) {
				t.Errorf("affirmativeOption = (%q, %v), want (%q, %v)", got, ok, c.want, c.wantOK)
			}
		})
	}
}

// A background-check consent addressed to the screening firm's privacy mailbox reads as a
// privacy field, in a language the agreeing words are not listed for. It must park rather
// than have an option picked for it — measured on 859 Korean forms of 2026-10-25.
func TestResolve_ConsentWithUnreadableOptionsParks(t *testing.T) {
	field := []MergedField{{
		ID: "question_6", Kind: "select", Required: true,
		Label:   "6. (필수) 지원자는 AIM Screening Limited(U.S., privacy@sterlingcheck.com)에게 i) 학력 조회, ii) 자격사항 조회",
		Options: opts("동의합니다", "동의하지 않습니다"),
	}}

	plan := Resolve(field, candidateprofile.Profile{PrivacyConsent: "yes"}.FieldsWithBankedAnswers(), false)

	if plan.FullyResolved() {
		t.Fatalf("fields = %+v, want the field to park", plan.Fields)
	}
}

// The permission covers the condition of applying. An optional consent is an extra the form
// offers, and a labelled gdpr field asking about marketing is a marketing opt-in.
func TestPrivacyConsent_OnlyTheRequiredConditionOfApplying(t *testing.T) {
	for name, f := range map[string]MergedField{
		"optional":                 {ID: "q", Label: "Privacy Policy", Kind: "select"},
		"gdpr id, marketing label": {ID: "gdpr", Label: "Send me marketing emails", Kind: "checkbox_group", Required: true},
	} {
		if isPrivacyConsentField(f) {
			t.Errorf("%s: qualified as a consent", name)
		}
	}
}
