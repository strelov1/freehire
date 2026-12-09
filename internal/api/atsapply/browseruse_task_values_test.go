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
		{"no country code, country from location", "0508429279", "Riyadh, Saudi Arabia", "+966508429279"},
		{"middle dots stripped", "+1·415·555·0100", "United States", "+14155550100"},
		{"parentheses and dashes", "(415) 555-0100", "Redwood City, CA, United States", "+14155550100"},
		{"Pakistani domestic mobile drops the trunk 0", "03001234567", "Lahore, Pakistan", "+923001234567"},
		// 10 digits opening with 0 under Pakistan (national length 10): not trunk+10, and no national
		// number opens with the trunk digit. Ambiguous, so kept rather than prefixed into a number
		// that cannot exist.
		{"ambiguous shape is kept, not prefixed", "0508429279", "Lahore, Pakistan", "0508429279"},
		{"empty location keeps value", "0508429279", "", "0508429279"},
		{"a city alone still names its country", "0508429279", "Riyadh", "+966508429279"},
		{"a bare national number is prefixed too", "508429279", "Riyadh, Saudi Arabia", "+966508429279"},
		{"letters kept: an already-typed ext or a vanity number is not ours to parse", "555-0100 ext. 22", "United States", "555-0100 ext. 22"},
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
	}
	for _, tc := range cases {
		if got := salaryNumber(tc.in); got != tc.want {
			t.Errorf("salaryNumber(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// The value the agent is told to type is normalized per field: a phone in E.164, a salary
// in a number input as a bare figure, a multi-city location reduced to its first city.
func TestBuildTask_TypesNormalizedValues(t *testing.T) {
	plan := Plan{Fields: []ResolvedField{
		{ID: "phone", Kind: "text", Value: "0508429279"},
		{ID: "question_1", Kind: "number", Value: "25000 GBP/year"},
		{ID: "candidate-location", Kind: "text", Value: "Riyadh, Saudi Arabia / Cairo, Egypt"},
		{ID: "first_name", Kind: "text", Value: "Ada"},
	}}
	merged := []MergedField{
		{ID: "phone", Label: "Phone"},
		{ID: "question_1", Label: "Salary Expectations"},
		{ID: "candidate-location", Label: "Location"},
		{ID: "first_name", Label: "First name"},
	}
	answers := map[string]string{"location": "Riyadh, Saudi Arabia / Cairo, Egypt"}

	task := buildTask(buildTaskInput{Plan: plan, Merged: merged, ApplyURL: "https://example.com/apply", Answers: answers})

	for _, want := range []string{
		`"Phone" (id "phone"): +966508429279`,
		`(id "question_1"): 25000`,
		`"Location" (id "candidate-location"): Riyadh, Saudi Arabia`,
		`"First name" (id "first_name"): Ada`,
	} {
		if !strings.Contains(task, want) {
			t.Errorf("task missing %q\n---\n%s", want, task)
		}
	}
	if strings.Contains(task, "Cairo") {
		t.Errorf("task should send the agent one city, not the multi-city profile string:\n%s", task)
	}
}

// A number input gets the bare figure; the candidate's currency and period are not typed into
// it. A value that is not a figure is left alone rather than squeezed into a number.
func TestBuildTask_NumberInputGetsTheBareFigure(t *testing.T) {
	plan := Plan{Fields: []ResolvedField{
		{ID: "q", Kind: "number", Value: "5000 USD/month"},
		{ID: "q2", Kind: "number", Value: "negotiable"},
	}}
	merged := []MergedField{{ID: "q", Label: "What is your expected yearly salary?"}, {ID: "q", Label: "Other"}}
	task := buildTask(buildTaskInput{Plan: plan, Merged: merged})
	if !strings.Contains(task, `(id "q"): 5000`) || !strings.Contains(task, `(id "q2"): negotiable`) {
		t.Errorf("task = %s", task)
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
