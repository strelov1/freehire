package applyform

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// loadTeamtailor parses the real apply page saved from a live posting (GET only, nothing
// submitted): one employer question of every shape the platform renders — boolean, choice,
// short and long text, a conditional question, the standard fields and two consents.
func loadTeamtailor(t *testing.T) Form {
	t.Helper()
	raw, err := os.ReadFile("testdata/forms/teamtailor.html")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := html.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return FromTeamtailor(doc)
}

func teamtailorField(t *testing.T, f Form, id string) Field {
	t.Helper()
	for _, got := range f.Fields {
		if got.ID == id {
			return got
		}
	}
	var ids []string
	for _, got := range f.Fields {
		ids = append(ids, got.ID)
	}
	t.Fatalf("no control %q among %v", id, ids)
	return Field{}
}

// Each employer question is a block carrying two hidden inputs and its control. The control's
// submit name carries the block's index, which is the identifier; the label is a <legend> or
// <label> with the required marker appended, and the requirement itself is a data attribute
// on the block.
func TestFromTeamtailorReadsTheQuestionShapes(t *testing.T) {
	form := loadTeamtailor(t)

	if form.Provider != "teamtailor" {
		t.Errorf("provider = %q, want teamtailor", form.Provider)
	}
	// Each question block carries two hidden bookkeeping inputs (its question id and the
	// picked-question id). A hidden control is not a question, and captured it would be a
	// required, unlabelled field on every form — so nothing could ever resolve.
	if got := len(form.Fields); got != 22 {
		var ids []string
		for _, f := range form.Fields {
			ids = append(ids, f.ID)
		}
		t.Errorf("captured %d controls, want the 22 real ones: %v", got, ids)
	}
	for _, f := range form.Fields {
		if strings.HasSuffix(f.ID, "[question_id]") || strings.HasSuffix(f.ID, "[picked_question_id]") {
			t.Errorf("captured %q, a hidden bookkeeping control rather than a question", f.ID)
		}
	}
	for _, tc := range []struct{ id, label string }{
		{"candidate[answers_attributes][0][boolean]", "Do you have a preferred first name?"},
		{"candidate[answers_attributes][5][choice]", "How many years of retail management experience do you have?"},
		{"candidate[answers_attributes][7][text]", "How would you describe yourself: introverted or extroverted? Please explain why."},
		{"candidate[first_name]", "First name"},
		{"candidate[resume_remote_url]", "Upload resume"},
	} {
		if got := teamtailorField(t, form, tc.id); got.Label != tc.label {
			t.Errorf("%s label = %q, want %q", tc.id, got.Label, tc.label)
		}
	}
	for _, tc := range []struct {
		id       string
		typ      FieldType
		required bool
	}{
		{"candidate[answers_attributes][0][boolean]", TypeBoolean, true},
		{"candidate[answers_attributes][1][text]", TypeText, false},
		{"candidate[answers_attributes][5][choice]", TypeSelect, true},
		{"candidate[answers_attributes][7][text]", TypeTextarea, true},
	} {
		got := teamtailorField(t, form, tc.id)
		if got.Type != tc.typ {
			t.Errorf("%s type = %q, want %q", tc.id, got.Type, tc.typ)
		}
		if got.Required != tc.required {
			t.Errorf("%s required = %v, want %v", tc.id, got.Required, tc.required)
		}
	}
}

// A choice question is several radios sharing one submit name; read one by one it would be a
// question per alternative. The option's label is a sibling <label for=…>, not the input's
// own text, and the submit value is the radio's value attribute.
func TestFromTeamtailorFoldsAChoiceIntoOneControlWithLabels(t *testing.T) {
	got := teamtailorField(t, loadTeamtailor(t), "candidate[answers_attributes][5][choice]")
	want := []Option{
		{Label: "5 or more", Value: "1"},
		{Label: "3-4", Value: "2"},
		{Label: "1-2", Value: "3"},
		{Label: "None", Value: "4"},
	}
	if len(got.Options) != len(want) {
		t.Fatalf("options = %+v, want %+v", got.Options, want)
	}
	for i, o := range got.Options {
		if o != want[i] {
			t.Errorf("option %d = %+v, want %+v", i, o, want[i])
		}
	}
}

// A yes/no question is the same shape with two alternatives. Its offered options are kept,
// labelled as the candidate reads them: a consumer must match a known answer against "Yes"
// or "No" and hand back the radio's value, never fill a value of its own.
func TestFromTeamtailorKeepsAYesNoQuestionsOptions(t *testing.T) {
	got := teamtailorField(t, loadTeamtailor(t), "candidate[answers_attributes][0][boolean]")
	want := []Option{{Label: "Yes", Value: "true"}, {Label: "No", Value: "false"}}
	if len(got.Options) != 2 || got.Options[0] != want[0] || got.Options[1] != want[1] {
		t.Errorf("options = %+v, want %+v", got.Options, want)
	}
}

// A consent box submits one literal value when ticked and nothing when not. That value is its
// single offered option, so a consumer ticks it with what the platform expects rather than a
// "yes" of its own — which would select nothing.
func TestFromTeamtailorKeepsAConsentBoxesSubmitValue(t *testing.T) {
	got := teamtailorField(t, loadTeamtailor(t), "candidate[consent_given]")
	if want := []Option{{Label: "1", Value: "1"}}; len(got.Options) != 1 || got.Options[0] != want[0] {
		t.Errorf("options = %+v, want %+v", got.Options, want)
	}
}

// The standard fields and the consent boxes are named, not numbered, and a consent arrives
// as a hidden "0" beside a checkbox for "1": one control, and the visible half decides the
// kind. On this employer's form the first box is the SMS notice, not a privacy policy.
func TestFromTeamtailorReadsTheNamedFields(t *testing.T) {
	form := loadTeamtailor(t)
	for _, tc := range []struct {
		id       string
		label    string
		typ      FieldType
		required bool
	}{
		{"candidate[first_name]", "First name", TypeText, true},
		{"candidate[last_name]", "Last name", TypeText, true},
		{"candidate[email]", "Email", TypeText, true},
		{"candidate[phone]", "Phone", TypeText, true},
		{"candidate[resume_remote_url]", "Upload resume", TypeFile, false},
		{"candidate[job_applications_attributes][0][cover_letter]", "Cover letter", TypeTextarea, false},
		{"candidate[consent_given]", "By providing your phone number and submitting this application, you agree to receive SMS messages from Example regarding your job application, interview scheduling, and recruitment updates. Message and data rates may apply. Message frequency may vary. You can reply STOP at any time to opt out.", TypeBoolean, true},
		{"candidate[consent_given_sms]", "Example can use my phone number for recruiting-related communication via SMS.", TypeBoolean, false},
	} {
		got := teamtailorField(t, form, tc.id)
		if got.Label != tc.label || got.Type != tc.typ || got.Required != tc.required {
			t.Errorf("%s = {%q %q %v}, want {%q %q %v}", tc.id, got.Label, got.Type, got.Required, tc.label, tc.typ, tc.required)
		}
	}
}

// The page serves no <input type=file>: each upload is a dropzone whose only server-rendered
// control is a disabled hidden input that later receives the file's remote URL. Reading only
// enabled controls would drop the résumé from the form, and an application could go out
// without it.
func TestFromTeamtailorReadsADropzoneAsAFileField(t *testing.T) {
	form := loadTeamtailor(t)
	resume := teamtailorField(t, form, "candidate[resume_remote_url]")
	if resume.Type != TypeFile || resume.Label != "Upload resume" {
		t.Errorf("resume = {%q %q}, want a file field labelled Upload resume", resume.Label, resume.Type)
	}
	other := teamtailorField(t, form, "candidate[file_remote_url]")
	if other.Type != TypeFile {
		t.Errorf("second upload = %q, want a file field", other.Type)
	}
	for _, id := range []string{"candidate[_destroy]", "candidate[id]", "candidate[delete_resume_remote_url]"} {
		for _, f := range form.Fields {
			if f.ID == id {
				t.Errorf("captured %q, bookkeeping rather than a question", id)
			}
		}
	}
}

// `disabled` is a boolean attribute: the page may write it bare, and reading its VALUE
// cannot tell "disabled" from "not disabled". A disabled control is one the candidate cannot
// answer, so it is not a question — but a dropzone's own input is still the résumé upload.
func TestFromTeamtailorSkipsABareDisabledControl(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<form id="job-application-form">
		<label for="q">Years of experience</label>
		<input type="text" name="candidate[answers_attributes][0][text]" id="q" disabled>
		<label for="r">Upload resume</label>
		<input type="hidden" name="candidate[resume_remote_url]" id="r" disabled data-forms--inputs--upload-preview-target="urlInput">
	</form>`))

	form := FromTeamtailor(doc)
	if len(form.Fields) != 1 || form.Fields[0].ID != "candidate[resume_remote_url]" || form.Fields[0].Type != TypeFile {
		var ids []string
		for _, f := range form.Fields {
			ids = append(ids, f.ID+"="+string(f.Type))
		}
		t.Errorf("fields = %v, want only the dropzone's upload", ids)
	}
}

func TestFromTeamtailorOnAPageWithoutAForm(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<html><body><p>Posting closed</p></body></html>"))
	if got := FromTeamtailor(doc); len(got.Fields) != 0 {
		t.Errorf("fields = %+v, want none for a page with no application form", got.Fields)
	}
}

func TestTeamtailorFetcherUsesThePostingHost(t *testing.T) {
	tr := &fakeTransport{body: "<html><body><p>nothing</p></body></html>"}
	_, err := fetcherFor["teamtailor"](tr).Fetch(t.Context(), Claimed{
		Provider: "teamtailor", ExternalID: "some-tenant.teamtailor.com:578723",
		URL: "https://careers.example.com/jobs/578723-store-manager-north-side",
	})
	// The board in the external id is the Teamtailor tenant; a company site on its own
	// domain serves the same form, and only the posting URL names that host.
	if want := "https://careers.example.com/jobs/578723/applications/new"; tr.gotURL != want {
		t.Errorf("fetched %q, want %q", tr.gotURL, want)
	}
	// A page with no form is not stored as "this employer asks for nothing".
	if err == nil || !strings.Contains(err.Error(), "no form found") {
		t.Errorf("err = %v, want a no-form error", err)
	}
}

func TestTeamtailorFetcherKeepsAGonePostingGone(t *testing.T) {
	tr := &fakeTransport{err: &goneErr{}}
	_, err := fetcherFor["teamtailor"](tr).Fetch(t.Context(), Claimed{
		ExternalID: "acme.teamtailor.com:1", URL: "https://careers.acme.com/jobs/1-engineer",
	})
	if !errors.Is(err, ErrPostingGone) {
		t.Errorf("err = %v, want ErrPostingGone", err)
	}
}

type goneErr struct{}

func (*goneErr) Error() string   { return "404" }
func (*goneErr) StatusCode() int { return 404 }

// The form address comes from the posting's URL, never from the board in the external id:
// that is the Teamtailor tenant, while the posting is served from whichever host the
// employer points at it. A stored URL that is not this posting's derives no address at all.
func TestTeamtailorFormURLDerivesTheAddressFromThePosting(t *testing.T) {
	for _, tc := range []struct {
		url, posting, want string
	}{
		{"https://careers.example.com/jobs/578723-store-manager-north-side", "578723", "https://careers.example.com/jobs/578723/applications/new"},
		{"https://acme.teamtailor.com/jobs/8811037", "8811037", "https://acme.teamtailor.com/jobs/8811037/applications/new"},
		{"https://acme.teamtailor.com/jobs/8811037-engineer/", "8811037", "https://acme.teamtailor.com/jobs/8811037/applications/new"},
		{"https://acme.teamtailor.com/jobs/8811037-engineer", "8811038", ""},
		{"https://acme.teamtailor.com/jobs", "8811037", ""},
		{"https://acme.teamtailor.com/", "8811037", ""},
		{"ftp://acme.teamtailor.com/jobs/8811037", "8811037", ""},
		{"::not a url::", "8811037", ""},
	} {
		got, ok := TeamtailorFormURL(tc.url, tc.posting)
		if tc.want == "" {
			if ok {
				t.Errorf("TeamtailorFormURL(%q) = %q, want no address", tc.url, got)
			}
			continue
		}
		if !ok || got != tc.want {
			t.Errorf("TeamtailorFormURL(%q) = %q, %v; want %q", tc.url, got, ok, tc.want)
		}
	}
}

// A URL whose path carries a different posting derives nothing, so the fetcher reports it
// rather than opening some other page.
func TestTeamtailorFetcherRefusesAMismatchedPostingURL(t *testing.T) {
	tr := &fakeTransport{}
	_, err := fetcherFor["teamtailor"](tr).Fetch(t.Context(), Claimed{
		ExternalID: "acme.teamtailor.com:8811037", URL: "https://acme.teamtailor.com/jobs/9999999-other-job",
	})
	if err == nil || tr.gotURL != "" {
		t.Errorf("err = %v, fetched %q; want a refusal and no request", err, tr.gotURL)
	}
}

// teamtailorStoredForm is the real apply page in its stored shape, so the display and count
// tests read the same data the live capture would write.
func teamtailorStoredForm(t *testing.T) Form {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "forms", "teamtailor.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f Form
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// On the job page the platform's own fields (name, email, the CV) are the basics line, not
// screening questions. Teamtailor marks an employer's question by its submit name,
// candidate[answers_attributes][…]; everything else is the standard application.
func TestTeamtailorDisplayFilesTheStandardFieldsAmongTheBasics(t *testing.T) {
	d := teamtailorStoredForm(t).ForDisplay()

	for _, basic := range []string{"First name", "Last name", "Email", "Phone", "Upload resume", "Cover letter"} {
		if !slices.Contains(d.Basics, basic) {
			t.Errorf("basics = %v, missing %q", d.Basics, basic)
		}
	}
	if n := len(d.Questions); n != 13 {
		t.Errorf("listed %d questions, want the 13 employer questions: %v", n, questionTexts(d))
	}
	// The consent boxes are legal boilerplate, not a basic the candidate prepares: left in, the
	// whole SMS paragraph sits on the job page beside "Email".
	for _, basic := range d.Basics {
		if strings.Contains(strings.ToLower(basic), "phone number") || strings.Contains(basic, "consent") {
			t.Errorf("a consent box reached the basics line: %q", basic)
		}
	}
	if len(d.Basics) != 7 {
		t.Errorf("basics = %v, want the seven standard fields", d.Basics)
	}
	essay := findQuestion(t, d, "How would you describe yourself: introverted or extroverted? Please explain why.")
	if !essay.Required || essay.Answer != "written answer" {
		t.Errorf("essay = %+v, want required with a written-answer hint", essay)
	}
	yesno := findQuestion(t, d, "Do you have a preferred first name?")
	if yesno.Answer != "yes / no" {
		t.Errorf("yes/no question hint = %q, want %q", yesno.Answer, "yes / no")
	}
}

// The count is the required half of that list: twelve of the thirteen questions are required
// (the conditional preferred-name one is not), and the consent boxes are not questions.
func TestTeamtailorRequiredQuestionsCountsOnlyTheEmployersRequiredOnes(t *testing.T) {
	if got, want := teamtailorStoredForm(t).RequiredQuestions(), 12; got != want {
		t.Errorf("RequiredQuestions() = %d, want %d", got, want)
	}
}
