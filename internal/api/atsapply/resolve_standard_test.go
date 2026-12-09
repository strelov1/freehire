package atsapply

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

func yesNo() []applyform.Option {
	return []applyform.Option{{Label: "Yes", Value: "1"}, {Label: "No", Value: "0"}}
}

// The blocking question labels production attempts parked on (aggregated, 45 days to
// 2026-12-08), each with the answer source that should now cover it.
func TestResolve_ContactAndIdentityLabelsResolveFromProfileFields(t *testing.T) {
	cases := []struct {
		label, id, key, want string
	}{
		{"Location", "1234567", "location", "Lisbon, Portugal"},
		{"Current Location", "field-9876543", "location", "Lisbon, Portugal"},
		{"Where are you currently based?", "question_1", "location", "Lisbon, Portugal"},
		{"Phone", "phone-number", "phone", "+351 900 000 000"},
		{"Phone number", "1234567890", "phone", "+351 900 000 000"},
		{"LinkedIn Profile", "question_6918299009", "linkedin", "https://linkedin.com/in/ada"},
		{"LinkedIn", "e44c00b3-feb7-42d1-a87b-b7cf09659e1f", "linkedin", "https://linkedin.com/in/ada"},
		{"Please provide a link to your LinkedIn profile.", "1234567891", "linkedin", "https://linkedin.com/in/ada"},
		{"Preferred First Name", "question_5", "first_name", "Ada"},
		{"Preferred Name", "question_6", "first_name", "Ada"},
		{"Github Profile", "1234567892", "github", "https://github.com/ada"},
		{"GitHub/GitLab (or equivalent) URL", "1234567893", "github", "https://github.com/ada"},
		{"Website or portfolio", "1234567894", "portfolio", "https://ada.dev"},
		{"Portfolio Link", "1234567895", "portfolio", "https://ada.dev"},
	}
	answers := map[string]string{
		"location": "Lisbon, Portugal", "phone": "+351 900 000 000",
		"linkedin": "https://linkedin.com/in/ada", "github": "https://github.com/ada",
		"portfolio": "https://ada.dev", "first_name": "Ada",
	}
	for _, tc := range cases {
		field := MergedField{ID: tc.id, Label: tc.label, Kind: "text", Required: true}
		plan := Resolve([]MergedField{field}, answers, false)
		if len(plan.Unmapped) != 0 || len(plan.Fields) != 1 || plan.Fields[0].Value != tc.want {
			t.Errorf("%q (id %q): plan = %+v, want it answered from %s", tc.label, tc.id, plan, tc.key)
		}
	}
}

// A label that merely mentions a contact word asks something else, and an optional contact
// field the candidate left empty stays untouched.
func TestResolve_ContactLabelRulesDoNotOverreach(t *testing.T) {
	park := []struct{ label, id string }{
		{"What is your country of residence?", "question_2"},
		{"Which state do you currently reside in?", "question_3"},
		{"What is the first line of your address?", "question_4"},
		{"What is your phone's area code?", "question_5"},
		{"Email Confirmation", "email_confirmation"},
		{"Do you have a valid work permit for Germany?", "question_6"},
	}
	answers := map[string]string{"location": "Lisbon, Portugal", "phone": "+351 900 000 000", "linkedin": "https://linkedin.com/in/ada"}
	for _, tc := range park {
		plan := Resolve([]MergedField{{ID: tc.id, Label: tc.label, Kind: "text", Required: true}}, answers, false)
		if len(plan.Fields) != 0 {
			t.Errorf("%q: filled %q from a contact fact, want parked", tc.label, plan.Fields[0].Value)
		}
	}

	optional := MergedField{ID: "question_9", Label: "Website", Kind: "text"}
	if plan := Resolve([]MergedField{optional}, answers, false); len(plan.Fields) != 0 {
		t.Errorf("an optional Website with no portfolio stated was filled: %+v", plan.Fields)
	}
}

// Greenhouse's own field id for "Preferred First Name" resolves by id as well as by label.
func TestResolve_PreferredNameIDResolvesFromFirstName(t *testing.T) {
	plan := Resolve([]MergedField{{ID: "preferred_name", Label: "Preferred First Name", Kind: "text"}}, map[string]string{"first_name": "Ada"}, false)
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "Ada" {
		t.Fatalf("plan = %+v, want preferred_name filled from first_name", plan)
	}
}

// An EEO/demographic question takes the form's own decline option, whatever the employer
// calls it — and never a demographic value.
func TestResolve_DemographicQuestionsTakeTheOfferedDeclineOption(t *testing.T) {
	cases := []struct {
		label string
		opts  []string
		want  string
		multi bool
	}{
		{"Gender: What gender do you most closely identify with?", []string{"Male", "Decline To Self Identify", "Female"}, "Decline To Self Identify", false},
		{"Please select up to 2 ethnicities that you most closely identify with.", []string{"Hispanic or Latino", "I don't wish to answer", "Asian", "White"}, "I don't wish to answer", true},
		{"Do you live with a disability (as outlined by the ADA)?", []string{"Yes, I have a disability, or have had one in the past", "No, I do not have a disability and have not had one in the past", "I do not want to answer"}, "I do not want to answer", false},
		{"Are you a veteran?", []string{"I am not a veteran", "Decline to self-identify", "I am a veteran"}, "Decline to self-identify", false},
		{"Are you a person of transgender experience?", []string{"No", "Yes", "Prefer not to respond"}, "Prefer not to respond", false},
		{"What sexual orientation do you most closely identify with?", []string{"Bisexual", "Heterosexual", "Prefer not to say"}, "Prefer not to say", true},
		{"What gender identity do you most closely identify with?", []string{"Non-binary", "Male", "Prefer to self-describe.", "I elect not to self-identify.", "Female"}, "I elect not to self-identify.", false},
		{"I identify my ethnicity as (mark all that apply)", []string{"White", "I choose not to provide this information", "Asian"}, "I choose not to provide this information", true},
		{"Race/Ethnic Background: What ethnicity do you most closely identify with?", []string{"White - Prefer not to say", "White - Irish", "Asian"}, "White - Prefer not to say", false},
		{"Você é uma pessoa com deficiência?", []string{"Sim", "Não", "Prefiro não responder"}, "Prefiro não responder", false},
	}
	for _, tc := range cases {
		f := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true, Multi: tc.multi}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		plan := Resolve([]MergedField{f}, map[string]string{}, false)
		if len(plan.Unmapped) != 0 || len(plan.Fields) != 1 || plan.Fields[0].Value != tc.want {
			t.Errorf("%q: plan = %+v, want the decline option %q", tc.label, plan, tc.want)
		}
	}
}

// No decline option on offer: the question stays with the candidate. "Prefer to
// self-identify" is a demographic choice, not a decline.
func TestResolve_DemographicQuestionWithoutADeclineOptionParks(t *testing.T) {
	cases := []struct {
		label string
		opts  []string
	}{
		{"Do you live with a disability?", []string{"No", "Yes"}},
		{"Are you a protected veteran?", []string{"I am not a protected veteran", "I am a protected veteran, but I choose not to self-identify the classifications to which I belong."}},
		{"Are you a veteran?", []string{"Decline to self-identify", "Decline to answer"}}, // two declines: which one is "the" decline?
		{"Please agree to the terms above:", []string{"Affirm", "Decline"}},               // "Decline" alone is an attestation's refusal, not a disclosure's
		{"What gender do you identify as?", []string{"Male", "Female", "Prefer to self-identify"}},
		{"I identify my ethnicity as", []string{"Other", "Speech", "Hearing", "Cognitive"}},
		{"What is your gender?", nil},
	}
	for _, tc := range cases {
		f := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		plan := Resolve([]MergedField{f}, map[string]string{}, false)
		if plan.FullyResolved() {
			t.Errorf("%q with options %v: filled %q, want parked", tc.label, tc.opts, plan.Fields[0].Value)
		}
	}

	// A free-text demographic question has nothing to decline into.
	text := MergedField{ID: "question_2", Label: "What is your nationality?", Kind: "text", Required: true}
	if plan := Resolve([]MergedField{text}, map[string]string{}, false); plan.FullyResolved() {
		t.Errorf("a free-text demographic question was filled with %q", plan.Fields[0].Value)
	}
}

// An application attestation names every EEO category in its policy text, and offers
// "Affirm | Decline" for the WHOLE application. It is not a demographic question: taking the
// "Decline" would refuse the application on the candidate's behalf, and "Affirm" is a legal
// statement only they can make. Neither is touched, and the "I authorize ... to contact
// references" sentence in the same text does not make it a work-authorization question.
func TestResolve_AnAttestationMentioningEEOCategoriesIsNotADemographicQuestion(t *testing.T) {
	label := "District Policy: The School does not discriminate on the basis of race, color, national origin, age, sex or disability. " +
		"I authorize the School to contact references provided for employment reference checks. Please agree to the terms above:"
	f := MergedField{ID: "question_13056530007", Label: label, Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Affirm", Value: "1"}, {Label: "Decline", Value: "0"}}}
	for _, answers := range []map[string]string{{}, {"visa_sponsorship_needed": "yes", "authorized_countries": "US"}} {
		for _, facts := range []Facts{{}, {JobCountries: []string{"us"}}} {
			if plan := Resolve([]MergedField{f}, answers, false, facts); len(plan.Fields) != 0 {
				t.Errorf("attestation answered %q: want left to the candidate", plan.Fields[0].Value)
			}
		}
	}
	if isDemographicLabel(label) || isWorkAuthLabel(label) {
		t.Errorf("policy boilerplate classified as a question about the candidate")
	}
}

// A sponsorship question whose options are STATEMENTS about needing sponsorship, not Yes/No.
// The candidate's own visa_sponsorship_needed names which statement is theirs; the posting's
// country is irrelevant to it, so it resolves with no Facts at all.
func TestResolve_SponsorshipQuestionWithStatementOptions(t *testing.T) {
	options := []applyform.Option{
		{Label: "I am legally authorized to work in Canada and do not require sponsorship.", Value: "0"},
		{Label: "I require employer sponsorship.", Value: "1"},
	}
	f := MergedField{ID: "question_1", Label: "What is your current work authorization status in Canada?", Kind: "select", Required: true, Options: options}
	cases := map[string]string{"no": "0", "yes": "1"}
	for stored, want := range cases {
		plan := Resolve([]MergedField{f}, map[string]string{"visa_sponsorship_needed": stored}, false)
		if len(plan.Fields) != 1 || plan.Fields[0].Value != want {
			t.Errorf("visa_sponsorship_needed=%s: plan = %+v, want option %s", stored, plan.Fields, want)
		}
	}
	if plan := Resolve([]MergedField{f}, map[string]string{}, false); plan.FullyResolved() {
		t.Errorf("answered with the sponsorship answer unstated: %+v", plan.Fields)
	}
	// Two options that both require sponsorship, or none that does: nothing to map onto.
	ambiguous := f
	ambiguous.Options = []applyform.Option{{Label: "I require employer sponsorship.", Value: "1"}, {Label: "I require sponsorship now.", Value: "2"}}
	if plan := Resolve([]MergedField{ambiguous}, map[string]string{"visa_sponsorship_needed": "yes"}, false); plan.FullyResolved() {
		t.Errorf("two sponsorship statements: picked %q, want parked", plan.Fields[0].Value)
	}
}

// A sensitive label that is NOT a demographic disclosure is never touched by the decline rule.
func TestResolve_DeclineRuleLeavesOtherSensitiveQuestionsAlone(t *testing.T) {
	cases := []struct {
		label string
		opts  []string
	}{
		{"What are your salary expectations?", []string{"Prefer not to say", "100k", "120k"}},
		{"Do you require sponsorship by an employer for your right to work in your current location?", []string{"Yes", "No", "Prefer not to answer"}},
		{"Qual é o seu CPF? (Formato: XXX.XXX.XXX-XX)", nil},
		{"By selecting Yes, I am consenting to the use of AI for evaluating my candidacy.", []string{"Yes", "No"}},
		{"Do you require any adjustments or accommodations during the recruitment process?", []string{"Yes", "No"}},
	}
	for _, tc := range cases {
		f := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		if plan := Resolve([]MergedField{f}, map[string]string{}, false); plan.FullyResolved() {
			t.Errorf("%q: filled %q, want left for its own source", tc.label, plan.Fields[0].Value)
		}
	}
}

func yesNoField(label string) MergedField {
	return MergedField{ID: "question_1", Label: label, Kind: "select", Required: true, Options: yesNo()}
}

// Work authorization is answered ONLY from the candidate's stated countries plus THIS
// posting's country, or from their stated sponsorship need. Both are structured facts; no
// model drafts either, and a missing fact parks exactly as before.
func TestResolve_WorkAuthorizationAnswersFromStructuredFacts(t *testing.T) {
	authUS := map[string]string{"authorized_countries": "US", "visa_sponsorship_needed": "no"}
	authBR := map[string]string{"authorized_countries": "BR", "visa_sponsorship_needed": "yes"}
	us := Facts{JobCountries: []string{"us"}}

	cases := []struct {
		name    string
		label   string
		answers map[string]string
		facts   Facts
		want    string // "1" yes, "0" no
	}{
		{"authorized in posting country", "Are you currently authorized to work in the U.S.?", authUS, us, "1"},
		{"authorized, wording 2", "Are you legally authorized to work in the United States?", authUS, us, "1"},
		{"not authorized in posting country", "Are you currently authorized to work in the U.S.?", authBR, us, "0"},
		{"posting spans two countries, one authorized", "Are you legally authorized to work in the United States or Canada?", map[string]string{"authorized_countries": "CA"}, Facts{JobCountries: []string{"us", "ca"}}, "1"},
		{"needs no sponsorship", "Do you now, or will you in the future, require immigration sponsorship to work at Reddit?", authUS, Facts{}, "0"},
		{"needs sponsorship", "Do you now, or in the future, require immigration sponsorship for employment visa status?", authBR, Facts{}, "1"},
		{"plain sponsorship ask", "Do you need visa sponsorship?", authUS, Facts{}, "0"},
	}
	for _, tc := range cases {
		plan := Resolve([]MergedField{yesNoField(tc.label)}, tc.answers, false, tc.facts)
		if len(plan.Unmapped) != 0 || len(plan.Fields) != 1 || plan.Fields[0].Value != tc.want {
			t.Errorf("%s (%q): plan = %+v, want option %q", tc.name, tc.label, plan, tc.want)
		}
	}
}

func TestResolve_WorkAuthorizationParksWithoutAFact(t *testing.T) {
	authUS := map[string]string{"authorized_countries": "US", "visa_sponsorship_needed": "no"}
	cases := []struct {
		name, label string
		answers     map[string]string
		facts       Facts
	}{
		{"nothing stated", "Are you currently authorized to work in the U.S.?", map[string]string{}, Facts{JobCountries: []string{"us"}}},
		{"posting country unknown", "Are you currently authorized to work in the U.S.?", authUS, Facts{}},
		{"sponsorship unstated", "Do you now or in the future require sponsorship?", map[string]string{"authorized_countries": "US"}, Facts{}},
		{"eligibility type asked, not yes/no", "Which best describes your work authorisation status for the location of the posting?", authUS, Facts{JobCountries: []string{"us"}}},
		{"conditional on eligibility", "If you are eligible, please select the status that allows you to work and live in that Country", authUS, Facts{JobCountries: []string{"us"}}},
	}
	for _, tc := range cases {
		f := yesNoField(tc.label)
		if strings.Contains(tc.label, "Which best describes") || strings.Contains(tc.label, "If you are eligible") {
			f.Options = nil
			f.Kind = "select"
		}
		if plan := Resolve([]MergedField{f}, tc.answers, false, tc.facts); plan.FullyResolved() {
			t.Errorf("%s: filled %q, want parked", tc.name, plan.Fields[0].Value)
		}
	}
}

// A country named only inside the question's words is NOT a fact this can use: the location
// dictionary resolves location lines ("Berlin (Germany)"), not sentences, and reading one out
// of prose would be a guess. Only the posting's own countries (jobs.countries) count.
func TestResolve_WorkAuthorizationIgnoresACountryNamedInTheQuestion(t *testing.T) {
	answers := map[string]string{"authorized_countries": "GB"}
	plan := Resolve([]MergedField{yesNoField("Do you currently have the right to work in the UK?")}, answers, false, Facts{})
	if plan.FullyResolved() {
		t.Fatalf("answered from a country parsed out of the question's words: %+v", plan.Fields)
	}
	// The same question on a posting known to be in the UK is answered.
	plan = Resolve([]MergedField{yesNoField("Do you currently have the right to work in the UK?")}, answers, false, Facts{JobCountries: []string{"gb"}})
	if len(plan.Unmapped) != 0 || plan.Fields[0].Value != "1" {
		t.Fatalf("plan = %+v, want Yes from authorized_countries on a UK posting", plan)
	}
}

// The stored country list is a list, not an answer: on a free-text work-authorization question
// it must not be typed into the box as "US, BR". Only the candidate's own sponsorship yes/no
// reaches a text field, verbatim.
func TestResolve_WorkAuthorizationTextQuestionNeverTakesTheCountryList(t *testing.T) {
	answers := map[string]string{"authorized_countries": "US, BR", "visa_sponsorship_needed": "No"}
	text := func(label string) MergedField {
		return MergedField{ID: "question_1", Label: label, Kind: "text", Required: true}
	}
	if plan := Resolve([]MergedField{text("Are you authorized to work in the US?")}, answers, false, Facts{JobCountries: []string{"us"}}); len(plan.Fields) != 0 {
		t.Errorf("a free-text authorization question was filled %q: want parked", plan.Fields[0].Value)
	}
	plan := Resolve([]MergedField{text("Will you require visa sponsorship?")}, answers, false, Facts{})
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "No" {
		t.Errorf("a free-text sponsorship question = %+v, want the stored yes/no verbatim", plan.Fields)
	}
	// A select whose stored answer is neither yes nor no has no option to pick.
	plan = Resolve([]MergedField{yesNoField("Will you require visa sponsorship?")}, map[string]string{"visa_sponsorship_needed": "maybe"}, false, Facts{})
	if plan.FullyResolved() {
		t.Errorf("a sponsorship select was answered from %q: want parked", "maybe")
	}
}

func TestResolve_SponsorshipQuestionIsNeverAnsweredNoWithoutTheFact(t *testing.T) {
	// Authorized in the country says nothing about needing sponsorship later.
	plan := Resolve([]MergedField{yesNoField("Will you now or in the future require visa sponsorship?")},
		map[string]string{"authorized_countries": "US"}, false, Facts{JobCountries: []string{"us"}})
	if plan.FullyResolved() {
		t.Fatalf("a sponsorship question was answered from authorized_countries: %+v", plan.Fields)
	}
}

// A "how did you hear" select with no job-board, Other or website option is not the
// drafter's to invent a story for: it parks.
func TestResolve_HowDidYouHearParksWhenNoOptionFits(t *testing.T) {
	f := MergedField{ID: "question_1", Label: "Where did you hear about us?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Search engines (Google, Yahoo, etc.)", Value: "0"}, {Label: "Careers Site", Value: "1"},
			{Label: "Referred/Recommended", Value: "2"}, {Label: "Linkedin", Value: "3"}, {Label: "Instagram", Value: "4"}, {Label: "TikTok", Value: "5"}}}
	plan := Resolve([]MergedField{f}, map[string]string{}, false)
	if plan.FullyResolved() || len(plan.Unmapped) != 1 || !strings.Contains(plan.Unmapped[0].Reason, "heard about the job") {
		t.Errorf("plan = %+v, want parked with the hear-about reason", plan)
	}
	// And it is not drafted either.
	withDraft, err := ResolveWithDrafting(context.Background(), []MergedField{f}, map[string]string{}, &fakeDrafter{answer: "A friend told me.", ok: true}, GroundingContext{}, false, nil, 1, 1)
	if err != nil || len(withDraft.Fields) != 0 {
		t.Errorf("drafted a hear-about answer: %+v (err %v)", withDraft.Fields, err)
	}
}

// A CEFR code beside a word is the form's own scale, and outranks the word: one form's
// "Basic" is B1 where another's is A1.
func TestResolve_EnglishLevelACodeOutranksTheWordBesideIt(t *testing.T) {
	opts := func(labels ...string) []applyform.Option {
		var out []applyform.Option
		for _, l := range labels {
			out = append(out, applyform.Option{Label: l, Value: l})
		}
		return out
	}
	// "Limited" is A1 in the word table; the code says A2, and the candidate's A2 goes there.
	f := MergedField{ID: "q", Label: "What is your level of fluency in English?", Kind: "select", Required: true,
		Options: opts("None", "Minimum [A1]", "Limited [A2]", "Basic [B1]", "Intermediate [B2]", "Advanced [C1]")}
	plan := Resolve([]MergedField{f}, map[string]string{"english_level": "A2"}, false)
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "Limited [A2]" {
		t.Errorf("plan = %+v, want the option carrying A2", plan)
	}
}

// A compound language ask is not a plain English level; it parks instead of being drafted.
func TestResolve_EnglishLevelParksOnACompoundLanguageAsk(t *testing.T) {
	f := MergedField{ID: "q", Label: "Are you proficient in reading, writing, and communicating with stakeholders in both English and Japanese?", Kind: "text", Required: true}
	plan := Resolve([]MergedField{f}, map[string]string{"english_level": "C1"}, false)
	if plan.FullyResolved() || !strings.Contains(plan.Unmapped[0].Reason, "English level") {
		t.Errorf("plan = %+v, want parked", plan)
	}
}

// English level: the CV's own language entry, mapped onto an option of the SAME rank.
func TestResolve_EnglishLevelFromTheCVLanguageEntry(t *testing.T) {
	cases := []struct {
		name, level string
		opts        []string
		want        string
	}{
		{"CEFR code to code", "C1", []string{"A1 (Beginner)", "A2 (Pre-Intermediate)", "B1 (Intermediate)", "B2 (Upper-Intermediate)", "C1 (Advanced)", "C2 (Native)"}, "C1 (Advanced)"},
		{"CEFR code to word", "B2", []string{"Beginner", "Intermediate", "Fluent", "Native / Bilingual", "None"}, "Fluent"},
		{"word to word", "Fluent", []string{"Beginner", "Intermediate", "Fluent", "Native / Bilingual"}, "Fluent"},
		{"native word to CEFR option", "Native", []string{"A1 / A2 Beginner", "B1 Intermediate", "B2 Upper Intermediate", "C1 Advanced", "C2 Proficient / Native"}, "C2 Proficient / Native"},
		{"advanced is C1", "Advanced", []string{"Basic", "Intermediate", "Advanced"}, "Advanced"},
	}
	for _, tc := range cases {
		f := MergedField{ID: "4353915", Label: "What is your level of proficiency in English?", Kind: "select", Required: true}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		answers := map[string]string{"english_level": tc.level}
		plan := Resolve([]MergedField{f}, answers, false)
		if len(plan.Unmapped) != 0 || plan.Fields[0].Value != tc.want {
			t.Errorf("%s (CV %q): plan = %+v, want %q", tc.name, tc.level, plan, tc.want)
		}
	}
}

func TestResolve_EnglishLevelParksWithoutAMappableFact(t *testing.T) {
	opts := []string{"Basic", "Conversational", "Professional", "Fluent/Native"}
	field := func(label string, options []string, kind string) MergedField {
		f := MergedField{ID: "4353915", Label: label, Kind: kind, Required: true}
		for _, o := range options {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		return f
	}
	cases := []struct {
		name, label, level string
		opts               []string
		kind               string
	}{
		{"no level on the CV", "What is your level of proficiency in English?", "", opts, "select"},
		{"unranked CV level", "What is your level of proficiency in English?", "good", opts, "select"},
		{"no option of that rank", "What is your level of proficiency in English?", "B2", []string{"Native Level", "Limited / No English language ability"}, "select"},
		{"not a level question", "Do you speak English?", "C1", nil, "select"},
		{"a select with no options declared", "What is your level of proficiency in English?", "C1", nil, "select"},
	}
	for _, tc := range cases {
		answers := map[string]string{"english_level": tc.level}
		plan := Resolve([]MergedField{field(tc.label, tc.opts, tc.kind)}, answers, false)
		if plan.FullyResolved() {
			t.Errorf("%s: filled %q, want parked", tc.name, plan.Fields[0].Value)
		}
	}
}

// "How did you hear" is not sensitive: a select takes a job-board-style option, else Other,
// else the employer's own site; free text answers "Job board".
func TestResolve_HowDidYouHear(t *testing.T) {
	selects := []struct {
		opts []string
		want string
	}{
		{[]string{"LinkedIn", "Indeed", "Facebook", "Google", "Referral", "Other"}, "Other"},
		{[]string{"Referral", "Company Website", "Job Board", "Social Media", "Other"}, "Job Board"},
		{[]string{"Job board (e.g., Indeed, DiversityJobs.com, investor job board)", "LinkedIn", "Referral"}, "Job board (e.g., Indeed, DiversityJobs.com, investor job board)"},
		{[]string{"LinkedIn", "Glassdoor", "Notion Blog", "Notion Employee", "Notion Website", "Conference or Meetup"}, "Notion Website"},
		{[]string{"Agency or Non-Fluidstack Recruiter", "Fluidstack Website", "Job Board (Indeed, Glassdoor, etc.)", "Other"}, "Job Board (Indeed, Glassdoor, etc.)"},
	}
	for _, tc := range selects {
		f := MergedField{ID: "4353919", Label: "How did you hear about us?", Kind: "select", Required: true}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		plan := Resolve([]MergedField{f}, map[string]string{}, false)
		if len(plan.Unmapped) != 0 || plan.Fields[0].Value != tc.want {
			t.Errorf("options %v: plan = %+v, want %q", tc.opts, plan, tc.want)
		}
	}

	for _, label := range []string{"How did you hear about this job?", "How did you first learn about Acme as an employer?", "Where did you hear about this role?", "Como você conheceu a nossa empresa?"} {
		plan := Resolve([]MergedField{{ID: "q", Label: label, Kind: "text", Required: true}}, map[string]string{}, false)
		if len(plan.Unmapped) != 0 || plan.Fields[0].Value != "Job board" {
			t.Errorf("%q: plan = %+v, want the free-text answer", label, plan)
		}
	}

	// A select offering nothing of the kind parks rather than naming a source the candidate
	// did not use, and a follow-up detail question is not the source question.
	detail := MergedField{ID: "q2", Label: "If you selected Employee Referral or Other, please specify:", Kind: "text", Required: true}
	if plan := Resolve([]MergedField{detail}, map[string]string{}, false); plan.FullyResolved() {
		t.Errorf("a referral-detail question was answered with %q", plan.Fields[0].Value)
	}
	park := MergedField{ID: "q3", Label: "How did you hear about us?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Current Customer", Value: "a"}, {Label: "Recruiter Outreach", Value: "b"}}}
	if plan := Resolve([]MergedField{park}, map[string]string{}, false); plan.FullyResolved() {
		t.Errorf("a select with no job-board, Other or website option was answered %q", plan.Fields[0].Value)
	}
}

// Onsite and relocation: only an explicit profile preference answers, and only a plain
// yes/no question of that kind.
func TestResolve_WorkModeAndRelocationFromExplicitPreferences(t *testing.T) {
	cases := []struct {
		name, label string
		answers     map[string]string
		want        string
	}{
		{"willing to relocate", "Are you willing to relocate?", map[string]string{"willing_to_relocate": "yes"}, "1"},
		{"relocation open on the job-search profile", "Are you willing to relocate?", map[string]string{"relocation_open": "yes"}, "1"},
		// The screening answer wins over the search preference, whichever says yes.
		{"screening answer outranks the search preference", "Are you willing to relocate?", map[string]string{"willing_to_relocate": "no", "relocation_open": "yes"}, "0"},
		{"not willing", "Are you willing to relocate for this role?", map[string]string{"willing_to_relocate": "no"}, "0"},
		{"open to onsite", "Our teams primarily work onsite. Is this a good fit for you?", map[string]string{"work_modes": "onsite, hybrid"}, "1"},
		{"remote only refuses onsite", "This role requires you to work fully on-site. Are you willing to do so?", map[string]string{"work_modes": "remote"}, "0"},
		{"hybrid asked, accepted", "Are you willing and able to work hybrid for this position?", map[string]string{"work_modes": "remote, hybrid"}, "1"},
		// Hybrid is not on this candidate's list, so the ask is declined whatever the schedule.
		{"onsite only refuses hybrid", "Are you able to work on a hybrid schedule?", map[string]string{"work_modes": "onsite"}, "0"},
		// A mode that is not accepted is declined whatever the schedule or the place says.
		{"remote only refuses an on-site ask in a named city", "Are you able to work on-site in Fort Worth, Texas?", map[string]string{"work_modes": "remote"}, "0"},
		{"remote only refuses a fixed schedule", "Can you reliably work on-site for the listed schedule?", map[string]string{"work_modes": "remote"}, "0"},
		{"hybrid only refuses a plainly full-time on-site ask", "This role requires working fully on-site. Are you willing to do so?", map[string]string{"work_modes": "hybrid"}, "0"},
		{"mode alone, accepted", "This role is on-site with no remote work. Are you comfortable with that?", map[string]string{"work_modes": "onsite, hybrid"}, "1"},
		{"remote-only refusal holds under a schedule", "Are you able to work from the Berlin office at least 3 days per week?", map[string]string{"work_modes": "remote"}, "0"},
	}
	for _, tc := range cases {
		plan := Resolve([]MergedField{yesNoField(tc.label)}, tc.answers, false)
		if len(plan.Unmapped) != 0 || plan.Fields[0].Value != tc.want {
			t.Errorf("%s (%q): plan = %+v, want option %q", tc.name, tc.label, plan, tc.want)
		}
	}
}

func TestResolve_WorkModeAndRelocationParkWithoutAnExplicitFit(t *testing.T) {
	relocYes := map[string]string{"willing_to_relocate": "yes"}
	opts := func(labels ...string) []applyform.Option {
		var out []applyform.Option
		for _, l := range labels {
			out = append(out, applyform.Option{Label: l, Value: l})
		}
		return out
	}
	cases := []struct {
		name, label string
		answers     map[string]string
		opts        []applyform.Option // nil: a plain Yes/No
	}{
		{"relocation unstated", "Are you willing to relocate?", map[string]string{}, nil},
		{"a closed relocation preference is not a refusal", "Are you willing to relocate?", map[string]string{"relocation_open": ""}, nil},
		{"relocation also asks where you live", "Are you based in Munich or willing to relocate?", relocYes, nil},
		{"relocation beside a commute", "Are you willing to relocate or commute in to the site listed?", relocYes, nil},
		{"relocation with a conditional option", "Are you willing to relocate for this employment opportunity?", relocYes,
			opts("Yes, I am willing to relocate", "No, I am not willing to relocate", "I am open to relocation under certain conditions")},
		{"remote question is not onsite", "Are you comfortable with working remotely?", map[string]string{"work_modes": "onsite"}, nil},
		{"work mode unstated", "This role requires you to work fully on-site. Are you willing?", map[string]string{}, nil},
		{"onsite tied to a schedule", "Can you be in our London office 3 days a week?", map[string]string{"work_modes": "onsite, hybrid"}, nil},
		{"onsite in a named city", "Are you able to work on-site in Fort Worth, Texas?", map[string]string{"work_modes": "remote, onsite"}, nil},
		{"the employer's office is a place", "This role involves regular in person collaboration in the Awin office. Are you comfortable with this requirement?", map[string]string{"work_modes": "onsite"}, nil},
		{"a listed schedule is a commitment", "Can you reliably work on-site for the listed schedule?", map[string]string{"work_modes": "onsite"}, nil},
		{"an office ask a hybrid candidate could satisfy either way", "Can you work from our office 2 days a week?", map[string]string{"work_modes": "remote, hybrid"}, nil},
		{"an on-site ask in a named city, for a hybrid candidate", "Are you able to work on-site in Fort Worth, Texas?", map[string]string{"work_modes": "remote, hybrid"}, nil},
		{"relocation beside the mode, even for a refusal", "Are you willing to relocate or commute in to the site listed?", map[string]string{"work_modes": "remote"}, nil},
		{"travel beside the mode", "This role involves frequent travel to meet with partners in person. Is that something you are able to accommodate?", map[string]string{"work_modes": "onsite"}, nil},
		{"schedule in other words", "Collaboration within our tech hubs is important to us, can you work 4 days from the office and 1 day per week from home?", map[string]string{"work_modes": "hybrid"}, nil},
		{"a non-yes/no onsite field", "This role requires on-site work.", map[string]string{"work_modes": "onsite"}, nil},
		{"how soon can you start", "How soon can you start?", relocYes, nil},
	}

	for _, tc := range cases {
		f := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true, Options: tc.opts}
		if tc.opts == nil {
			f.Options = yesNo()
		}
		if tc.name == "a non-yes/no onsite field" {
			f.Options = []applyform.Option{{Label: "I understand", Value: "u"}}
		}
		if plan := Resolve([]MergedField{f}, tc.answers, false); plan.FullyResolved() {
			t.Errorf("%s (%q): filled %q, want parked", tc.name, tc.label, plan.Fields[0].Value)
		}
	}
}

// The model never drafts these: a work-authorization, demographic or work-mode question that
// parks deterministically stays parked, whatever the drafter would say.
func TestResolveWithDrafting_NeverDraftsWorkModeOrBritishSpelledAuthorization(t *testing.T) {
	labels := []string{
		"Which best describes your work authorisation status for the location of the posting?",
		"Are you willing to relocate?",
		"This role requires you to work fully on-site. Are you willing to do so?",
		"Are you legally eligible to work in the country where this job is located?",
		"Do you have the right to work in France?",
	}
	for _, label := range labels {
		if draftable(MergedField{ID: "q", Label: label, Kind: "select", Required: true}) {
			t.Errorf("%q is draftable; a %s question must park, not be drafted", label, "work-authorization/work-mode")
		}
		drafter := &fakeDrafter{answer: "Yes", ok: true}
		plan, err := ResolveWithDrafting(context.Background(), []MergedField{yesNoField(label)}, map[string]string{}, drafter, GroundingContext{}, false, nil, 1, 1)
		if err != nil || plan.FullyResolved() {
			t.Errorf("%q: drafted into %+v (err %v), want parked", label, plan.Fields, err)
		}
	}
}

// A decline-picked option and a profile-derived yes/no are shown to the candidate before
// approval exactly as they will be submitted.
func TestPreviewAnswers_ShowsWhatTheSubmitPassResolves(t *testing.T) {
	fields := []MergedField{
		{ID: "q1", Label: "Are you a protected veteran?", Kind: "select", Required: true,
			Options: []applyform.Option{{Label: "I am not a veteran", Value: "a"}, {Label: "Decline to self-identify", Value: "b"}, {Label: "I am a veteran", Value: "c"}}},
		{ID: "q2", Label: "How did you hear about us?", Kind: "text", Required: true},
		{ID: "q3", Label: "Are you currently authorized to work in the U.S.?", Kind: "select", Required: true, Options: yesNo()},
		{ID: "q4", Label: "Are you a person of transgender experience?", Kind: "select", Required: true, Options: yesNo()},
	}
	answers := map[string]string{"authorized_countries": "US"}

	// The preview pass and the submit pass go through the same resolver, with the same facts.
	preview := PreviewAnswers(fields, answers, false, Facts{JobCountries: []string{"us"}})
	got := map[string]string{}
	for _, f := range preview.Fields {
		got[f.Label] = f.Value
	}
	if got["Are you a protected veteran?"] != "b" || got["How did you hear about us?"] != "Job board" || got["Are you currently authorized to work in the U.S.?"] != "1" {
		t.Fatalf("preview fields = %+v, want the submit pass's deterministic answers shown", preview.Fields)
	}
	if len(preview.Pending) != 1 || preview.Pending[0].Label != "Are you a person of transgender experience?" {
		t.Fatalf("preview.Pending = %+v, want only the question with no decline option", preview.Pending)
	}
}
