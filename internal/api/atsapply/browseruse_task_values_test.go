package atsapply

import (
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
)

const parkedStatus = autoapply.StatusParked

func TestNormalizePhoneE164(t *testing.T) {
	cases := []struct {
		name     string
		phone    string
		location string
		want     string
	}{
		{"already international", "+1 415 555 0100", "San Francisco, United States", "+14155550100"},
		{"an explicit +code is the candidate's statement wherever they live", "+7 916 123 45 67", "Berlin, Germany", "+79161234567"},
		{"no country code, country from location", "0508429279", "Riyadh, Saudi Arabia", "+966508429279"},
		{"middle dots stripped", "+1·415·555·0100", "United States", "+14155550100"},
		// Where a candidate lives is not evidence of where their number is from: a relocated
		// candidate keeps a home-country number. "89161234567" is a Russian mobile typed with its
		// trunk 8; prefixing Germany's code would send the employer a valid-looking wrong number.
		{"a home-country number under the residence country is kept", "89161234567", "Berlin, Germany", "89161234567"},
		// The US has no trunk digit, so a bare 10-digit number can never be shown to be American
		// rather than, say, British: kept rather than guessed.
		{"no trunk digit means no evidence: kept", "(415) 555-0100", "Redwood City, CA, United States", "(415) 555-0100"},
		{"Pakistani domestic mobile drops the trunk 0", "03001234567", "Lahore, Pakistan", "+923001234567"},
		// Opens with the trunk 0 but the remainder is 9 digits, and Pakistan writes 10: not that
		// country's shape, so kept rather than prefixed.
		{"trunk digit with the wrong national length is kept", "0508429279", "Lahore, Pakistan", "0508429279"},
		{"empty location keeps value", "0508429279", "", "0508429279"},
		{"a city alone still names its country", "0508429279", "Riyadh", "+966508429279"},
		{"a bare national number without the trunk is kept: no evidence it is Saudi", "508429279", "Riyadh, Saudi Arabia", "508429279"},
		{"letters kept: an already-typed ext or a vanity number is not ours to parse", "555-0100 ext. 22", "United States", "555-0100 ext. 22"},
		// An extension must never be welded onto the number: +1 415 555 0100 ext. 22 is not the
		// number +1415555010022.
		{"international with an extension is kept whole", "+1 415 555 0100 ext. 22", "United States", "+1 415 555 0100 ext. 22"},
		{"extension marker x is kept whole", "+44 7400 123456 x99", "United Kingdom", "+44 7400 123456 x99"},
		{"too short to be a phone keeps value", "12", "United States", "12"},
		{"GB drops the trunk 0", "07400 123456", "London, United Kingdom", "+447400123456"},
		{"Egypt", "01012345678", "Cairo, Egypt", "+201012345678"},
		{"value that already carries another country's code is kept", "+44 7400 123456", "Riyadh, Saudi Arabia", "+447400123456"},
		{"multi-city profile uses the first city", "0508429279", "Riyadh, Saudi Arabia / Cairo, Egypt", "+966508429279"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizePhoneE164(tc.phone, tc.location); got != tc.want {
				t.Errorf("normalizePhoneE164(%q, %q) = %q, want %q", tc.phone, tc.location, got, tc.want)
			}
		})
	}
}

func TestNormalizeLocationFirstCity(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Riyadh, Saudi Arabia / Cairo, Egypt", "Riyadh, Saudi Arabia"},
		{"Riyadh, Saudi Arabia / Cairo, Egypt / Dubai, UAE", "Riyadh, Saudi Arabia"},
		{"Lahore, Pakistan", "Lahore, Pakistan"},
		{"Redwood City, CA, United States", "Redwood City, CA, United States"},
		{"  ", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := firstLocation(tc.in); got != tc.want {
			t.Errorf("firstLocation(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeSalaryNumber(t *testing.T) {
	cases := []struct{ in, want string }{
		{"25000 GBP/year", "25000"},
		{"60000 USD per year", "60000"},
		{"30,000", "30000"},
		// A decimal dot is never read as a thousands separator: 30.5 is not 305. Whether "30.000"
		// means 30k (EU) or 30 (US) cannot be known, so a figure with a dot is left alone rather
		// than guessed — a wrong salary goes to an employer either way.
		{"30.000", "30.000"},
		{"30.5", "30.5"},
		{"60000 USD", "60000"},
		{"60000", "60000"},
		// Not a bare figure: a free-text answer is not rewritten into a number.
		{"negotiable, around 60k", "negotiable, around 60k"},
		{"", ""},
		{"60000 USD/year - 80000 USD/year", "60000 USD/year - 80000 USD/year"},
		// A comma followed by two digits is a decimal comma, not a thousands group: 25000,50 is
		// not 2500050. Left alone rather than turned into a salary a hundred times too large.
		{"25000,50 EUR/year", "25000,50 EUR/year"},
		{"30,5", "30,5"},
		// A qualifier is not a unit: "max" is three uppercase letters, "%" tokenizes to nothing.
		{"5 max", "5 max"},
		{"5%", "5%"},
		{"5000 + bonus", "5000 + bonus"},
	}
	for _, tc := range cases {
		if got := salaryNumber(tc.in); got != tc.want {
			t.Errorf("salaryNumber(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// The value the agent is told to type is normalized per field: a phone in E.164, a salary
// in a number input as a bare figure, a multi-city location reduced to its first city. The
// merged fields carry Kind: "number", since taskValue reads it from there, not from the plan.
func TestBuildTask_TypesNormalizedValues(t *testing.T) {
	plan := Plan{Fields: []ResolvedField{
		{ID: "phone", Kind: "text", Value: "0508429279"},
		{ID: "question_1", Kind: "number", Value: "25000 GBP/year"},
		{ID: "candidate-location", Kind: "text", Value: "Riyadh, Saudi Arabia / Cairo, Egypt"},
		{ID: "first_name", Kind: "text", Value: "Ada"},
	}}
	merged := []MergedField{
		{ID: "phone", Label: "Phone", Kind: "text"},
		{ID: "question_1", Label: "Salary Expectations", Kind: "number"},
		{ID: "candidate-location", Label: "Location", Kind: "text"},
		{ID: "first_name", Label: "First name", Kind: "text"},
	}
	answers := map[string]string{"location": "Riyadh, Saudi Arabia / Cairo, Egypt"}

	task := buildTask(buildTaskInput{Plan: plan, Merged: merged, ApplyURL: "https://example.com/apply", Answers: answers})

	for _, want := range []string{
		`- "Phone" (id "phone"): +966508429279` + "\n",
		`- "Salary Expectations" (id "question_1"): 25000 — the candidate stated this figure in GBP: if the form's field is in a different currency, park rather than convert` + "\n",
		`- "Location" (id "candidate-location"): Riyadh, Saudi Arabia` + "\n",
		`- "First name" (id "first_name"): Ada` + "\n",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("task missing the whole line %q\n---\n%s", want, task)
		}
	}
	if strings.Contains(task, "Cairo") || strings.Contains(task, "GBP/year") {
		t.Errorf("task should send one city and a bare figure:\n%s", task)
	}
}

// A number input gets the bare figure and, when one was stated, its currency: a number input
// cannot carry a currency, so the agent is told to park rather than let a USD figure fill a
// GBP field. A value that is not a plain figure keeps its meaning.
// The merged field carries Kind "number", or the test would pass without ever normalizing.
func TestBuildTask_NumberInputGetsTheBareFigure(t *testing.T) {
	plan := Plan{Fields: []ResolvedField{
		{ID: "q_yearly", Kind: "number", Value: "60000 USD/year"},
		{ID: "q_text", Kind: "number", Value: "negotiable"},
		{ID: "q_comma", Kind: "number", Value: "25000,50 EUR/year"},
	}}
	merged := []MergedField{
		{ID: "q_yearly", Label: "What is your expected yearly salary?", Kind: "number"},
		{ID: "q_text", Label: "Other", Kind: "number"},
		{ID: "q_comma", Label: "Salary expectations", Kind: "number"},
	}
	task := buildTask(buildTaskInput{Plan: plan, Merged: merged})
	for _, want := range []string{
		`(id "q_yearly"): 60000 — the candidate stated this figure in USD: if the form's field is in a different currency, park rather than convert` + "\n",
		`(id "q_text"): negotiable` + "\n",
		`(id "q_comma"): 25000,50 EUR/year` + "\n",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("task missing the whole line %q\n---\n%s", want, task)
		}
	}
	if strings.Contains(task, "2500050") {
		t.Errorf("a decimal comma was read as a thousands group:\n%s", task)
	}
}

func TestAbsoluteURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"linkedin.com/in/ada", "https://linkedin.com/in/ada"},
		{"www.linkedin.com/in/ada/", "https://www.linkedin.com/in/ada/"},
		{" github.com/ada ", "https://github.com/ada"},
		{"ada.dev", "https://ada.dev"},
		{"ada.dev?ref=cv", "https://ada.dev?ref=cv"},
		{"https://linkedin.com/in/ada", "https://linkedin.com/in/ada"},
		{"http://ada.dev", "http://ada.dev"},
		// A handle is not an address: making one would guess at it.
		{"ada", "ada"},
		{"@ada", "@ada"},
		{"ada@ada.dev", "ada@ada.dev"},
		{"see linkedin.com/in/ada", "see linkedin.com/in/ada"},
		{"localhost:3000", "localhost:3000"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := absoluteURL(tc.in); got != tc.want {
			t.Errorf("absoluteURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Ashby's URL inputs refuse a profile link stored without its scheme ("Please enter a URL."),
// and the agent, told to type values exactly, parked on it again on every retry. The link now
// reaches it whole, found the same two ways it is answered: by id and by label. A field that
// is not a link keeps a value that merely looks like one.
func TestBuildTask_ProfileLinksCarryTheirScheme(t *testing.T) {
	plan := Plan{Fields: []ResolvedField{
		{ID: "0252d1f0-9ca9-4e31-b83d-75111edcf8b8", Kind: "text", Value: "linkedin.com/in/ada"},
		{ID: "github", Kind: "text", Value: "github.com/ada"},
		{ID: "4e608408-12e9-40d8-a098-7773df947604", Kind: "text", Value: "ada"},
		{ID: "question_7", Kind: "text", Value: "ada.dev"},
	}}
	merged := []MergedField{
		{ID: "0252d1f0-9ca9-4e31-b83d-75111edcf8b8", Label: "Please provide a link to your LinkedIn profile", Kind: "text"},
		{ID: "github", Label: "GitHub", Kind: "text"},
		{ID: "4e608408-12e9-40d8-a098-7773df947604", Label: "GitHub  profile", Kind: "text"},
		{ID: "question_7", Label: "Which product of ours do you use most?", Kind: "text"},
	}

	task := buildTask(buildTaskInput{Plan: plan, Merged: merged})

	for _, want := range []string{
		`(id "0252d1f0-9ca9-4e31-b83d-75111edcf8b8"): https://linkedin.com/in/ada` + "\n",
		`(id "github"): https://github.com/ada` + "\n",
		`(id "4e608408-12e9-40d8-a098-7773df947604"): ada` + "\n",
		`(id "question_7"): ada.dev` + "\n",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("task missing the whole line %q\n---\n%s", want, task)
		}
	}
}

func TestBuildTask_StatesTheAutocompleteRule(t *testing.T) {
	task := strings.ToLower(buildTask(buildTaskInput{}))
	for _, want := range []string{"same city", "same country", "never choose a suggestion naming a different city", "parked: <field label> | <why"} {
		if !strings.Contains(task, want) {
			t.Errorf("task missing %q", want)
		}
	}
}

func TestParkedField(t *testing.T) {
	cases := []struct {
		name, detail string
		wantLabel    string
		wantReason   string
	}{
		{"named", "Phone | The form rejected the exact phone value as invalid.", "Phone", "The form rejected the exact phone value as invalid."},
		{"absent: no separator", "The page marked 0508429279 invalid under the default +1 country code", "", "The page marked 0508429279 invalid under the default +1 country code"},
		{"an empty label is no label", " | the form would not take it", "", " | the form would not take it"},
		{"a separator inside the reason keeps only the first split", "Salary | the field wanted 25000 | I did not submit", "Salary", "the field wanted 25000 | I did not submit"},
		{"label bounded", strings.Repeat("L", 300) + " | why", strings.Repeat("L", 120), "why"},
		// The cap counts characters: cutting inside a multi-byte one leaves invalid UTF-8.
		{"label cap counts runes", strings.Repeat("я", 300) + " | why", strings.Repeat("я", 120), "why"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			label, reason := parkedField(tc.detail)
			if label != tc.wantLabel || reason != tc.wantReason {
				t.Errorf("parkedField(%q) = (%q, %q), want (%q, %q)", tc.detail, label, reason, tc.wantLabel, tc.wantReason)
			}
		})
	}
}

func TestResultForParkedReport_NamesTheFieldItCouldNotFill(t *testing.T) {
	res := resultForParkedReport("Phone | The form rejected the exact phone value as invalid.")
	if res.Status != parkedStatus {
		t.Fatalf("status = %v, want parked", res.Status)
	}
	if len(res.Unmapped) != 1 || res.Unmapped[0].Label != "Phone" || res.Unmapped[0].Reason != "The form rejected the exact phone value as invalid." {
		t.Errorf("Unmapped = %+v, want the named field", res.Unmapped)
	}
	if res.Reason == "" {
		t.Error("Reason should keep the full park text for last_error")
	}
}

func TestResultForParkedReport_NoFieldNamedFallsBackToToday(t *testing.T) {
	res := resultForParkedReport("The page marked 0508429279 invalid under the default +1 country code")
	if res.Status != parkedStatus || len(res.Unmapped) != 0 {
		t.Errorf("res = %+v, want a plain park with no named field", res)
	}
}

// A captcha refusal names no question: nothing about the candidate's data was wrong, and a
// "field" here would be put to the candidate as something to fix.
func TestResultForParkedReport_ACaptchaRefusalNamesNoField(t *testing.T) {
	res := resultForParkedReport("Captcha | There was an error verifying your application. Please try again.")
	if res.Status != autoapply.StatusCaptchaRefused || len(res.Unmapped) != 0 {
		t.Errorf("res = %+v, want a captcha refusal with no named field", res)
	}
}

// A figure with no stated currency is sent bare, with nothing for the agent to compare.
func TestBuildTask_NumberWithoutCurrencyIsSentBare(t *testing.T) {
	task := buildTask(buildTaskInput{
		Plan:   Plan{Fields: []ResolvedField{{ID: "yoe", Kind: "number", Value: "5"}}},
		Merged: []MergedField{{ID: "yoe", Label: "Years of experience", Kind: "number"}},
	})
	if !strings.Contains(task, `(id "yoe"): 5`+"\n") || strings.Contains(task, "stated this figure in") {
		t.Errorf("task = %s", task)
	}
}
