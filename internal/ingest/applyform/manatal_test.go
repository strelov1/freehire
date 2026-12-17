package applyform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// The fixtures are one real posting, saved 2026-12-16 with GET only: the form endpoint's answer
// (manatal_form.json, untouched — its labels name no employer) and the apply page that carries
// its job id (manatal_apply.html, trimmed, tenant slug replaced). The form is the widest of
// 117 sampled ones that users applied to: the built-in fields, the slug-rendered selects,
// salary, choice questions, placeholder choices on text fields, a social link and a job-only
// checkbox.
const (
	manatalPostingURL = "https://www.careers-page.com/example-tenant/job/W35YW87W"
	manatalApplyURL   = "https://www.careers-page.com/example-tenant/job/W35YW87W/apply"
	manatalFormURL    = "https://www.careers-page.com/api/v1.0/jobs/3895774/application-form/"
)

func manatalApplyPage(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "forms", "manatal_apply.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func manatalFormBody(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "forms", "manatal_form.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func loadManatalFields(t *testing.T) []ManatalField {
	t.Helper()
	var fields []ManatalField
	if err := json.Unmarshal([]byte(manatalFormBody(t)), &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

// manatalControlCase is the control one captured field should be: its type, the word that
// decided it, and how many options it offers.
type manatalControlCase struct {
	id      string
	typ     FieldType
	raw     string
	options int
}

func checkManatalControls(t *testing.T, form Form, cases []manatalControlCase) {
	t.Helper()
	for _, tc := range cases {
		got := fieldByID(t, form, tc.id)
		if got.Type != tc.typ || got.RawType != tc.raw || len(got.Options) != tc.options {
			t.Errorf("%s = type %q raw %q with %d options, want %q %q with %d", tc.id, got.Type, got.RawType, len(got.Options), tc.typ, tc.raw, tc.options)
		}
	}
}

// A candidate field is named by its slug, which survives the tenant relabelling it; the résumé
// by its kind; everything else by the only name it has, its numeric id. The terms box the page
// adds under the questions comes last, under the page's own input name.
func TestFromManatalNamesEachFieldByWhatItIs(t *testing.T) {
	form := FromManatal(loadManatalFields(t), true)

	if form.Provider != "manatal" {
		t.Errorf("provider = %q, want manatal", form.Provider)
	}
	var ids []string
	for _, f := range form.Fields {
		ids = append(ids, f.ID)
	}
	want := []string{
		"full_name", "email", "phone_number", "birth_date", "years_of_experience", "description",
		"latest_degree", "current_notice_period", "current_position", "current_salary", "currentfixedctc",
		"expected_salary", "expectedfixedctc", "familiarwiththeconceptofequitybasedcompensation",
		"thoughtsonworkinginacompanywherecompensationmayincludeequityasalongtermvalueproposition",
		"willingtoworkondeferredcompensation", "city", "city_b", "1353292",
		"interestinentrepreneurshipasacareeroption", "interestinbecomingaglobalprofessional",
		"resume", "1398428", ManatalTermsID,
	}
	if !slices.Equal(ids, want) {
		t.Errorf("ids =\n%v\nwant\n%v", ids, want)
	}
	if got := fieldByID(t, form, "description"); got.Label != "Skills" || !got.Required {
		t.Errorf("description = %+v, want the tenant's own required \"Skills\" label", got)
	}
	if terms := fieldByID(t, form, ManatalTermsID); !terms.Required || terms.Type != TypeBoolean {
		t.Errorf("terms box = %+v, want a required checkbox", terms)
	}
	if hasField(FromManatal(loadManatalFields(t), false), ManatalTermsID) {
		t.Error("the terms box was captured for a tenant that does not require it")
	}
}

// Each control is the one the page renders, decided in the page template's order: a built-in
// rendered by its slug wins over the kind the endpoint reports for it, and a placeholder
// choice on a text or number field is not an option.
func TestFromManatalReadsTheControlThePageRenders(t *testing.T) {
	form := FromManatal(loadManatalFields(t), true)

	checkManatalControls(t, form, []manatalControlCase{
		{"full_name", TypeText, "char", 0},
		{"description", TypeTextarea, "longtext", 0},
		{"birth_date", TypeDate, "datetime", 0},
		{"expected_salary", TypeNumber, "expected_salary", 0},
		{"current_notice_period", TypeSelect, "current_notice_period", 14},
		{"years_of_experience", TypeSelect, "years_of_experience", 21},
		{"familiarwiththeconceptofequitybasedcompensation", TypeSelect, "multiple_choice", 2},
		// "text" and "number" fields the endpoint pads with ["Option 1"].
		{"thoughtsonworkinginacompanywherecompensationmayincludeequityasalongtermvalueproposition", TypeText, "char", 0},
		{"currentfixedctc", TypeNumber, "integer", 0},
		{"1353292", TypeText, "social_media", 0},
		{"resume", TypeFile, "resume", 0},
		{"1398428", TypeBoolean, "boolean", 0},
	})

	// The notice period submits a duration and the years of experience a count, not the text a
	// candidate reads.
	notice := fieldByID(t, form, "current_notice_period")
	for _, want := range []Option{{Label: "Immediately", Value: "0"}, {Label: "30 days", Value: "30 00:00:00"}, {Label: "120+ days", Value: "121 00:00:00"}} {
		if !slices.Contains(notice.Options, want) {
			t.Errorf("notice period options lack %+v: %v", want, notice.Options)
		}
	}
	if years := fieldByID(t, form, "years_of_experience"); !slices.Contains(years.Options, Option{Label: "5+ year", Value: "5"}) {
		t.Errorf("years of experience options lack 5+ year: %v", years.Options)
	}
	// A choice submits its own text.
	if choice := fieldByID(t, form, "willingtoworkondeferredcompensation"); !slices.Equal(choice.Options, []Option{
		{Label: "Yes", Value: "Yes"}, {Label: "No", Value: "No"}, {Label: "Need more information", Value: "Need more information"},
	}) {
		t.Errorf("choice options = %v", choice.Options)
	}
}

// The shapes the fixture does not carry, each as the endpoint sends it.
func TestFromManatalReadsTheRemainingShapes(t *testing.T) {
	var fields []ManatalField
	if err := json.Unmarshal([]byte(`[
		{"id": 1, "label": "English Level", "is_required": true, "field_type": "candidate_field", "client_field_slug": "englishlevel", "client_field_field_type": "dropdown", "client_field_answer_choices": ["C1 - Advanced", "B2 - Upper Intermediate"], "response_type": "char"},
		{"id": 2, "label": "Languages you know", "is_required": false, "field_type": "candidate_field", "client_field_slug": "langs", "client_field_field_type": "checkbox", "client_field_answer_choices": ["Polish", "English"], "response_type": "array"},
		{"id": 3, "label": "Gender", "is_required": true, "field_type": "candidate_field", "client_field_slug": "gender", "client_field_field_type": "text", "client_field_answer_choices": [], "response_type": "char"},
		{"id": 4, "label": "Nationality", "is_required": true, "field_type": "candidate_field", "client_field_slug": "nationalities", "client_field_field_type": "text", "client_field_answer_choices": [], "response_type": "char"},
		{"id": 5, "label": "Education", "is_required": true, "field_type": "educations", "client_field_slug": null, "client_field_field_type": "", "client_field_answer_choices": [], "response_type": "char"},
		{"id": 6, "label": "Certifications", "is_required": false, "field_type": "attachment", "client_field_slug": null, "client_field_field_type": "", "client_field_answer_choices": [], "response_type": "char"},
		{"id": 7, "label": "Phone Number", "is_required": true, "field_type": "candidate_field", "client_field_slug": "", "client_field_field_type": "", "client_field_answer_choices": [], "response_type": "char"},
		{"id": 8, "label": "Signature", "is_required": true, "field_type": "other", "client_field_slug": null, "client_field_field_type": "", "client_field_answer_choices": [], "response_type": "drawing"}
	]`), &fields); err != nil {
		t.Fatal(err)
	}
	form := FromManatal(fields, false)

	checkManatalControls(t, form, []manatalControlCase{
		{"englishlevel", TypeSelect, "dropdown", 2},
		{"langs", TypeMultiSelect, "checkbox", 2},
		{"gender", TypeSelect, "gender", 3},
		// Its options come from another endpoint, which a capture does not fetch.
		{"nationalities", TypeMultiSelect, "nationalities", 0},
		// A history of entries is no control in the vocabulary.
		{"5", "", "educations", 0},
		{"6", TypeFile, "attachment", 0},
		// A candidate field without a slug has only its id.
		{"7", TypeText, "char", 0},
		// An answer shape nobody mapped yields no type, its word kept.
		{"8", "", "drawing", 0},
	})
}

func TestReadManatalApplyPageReadsTheJobIDAndTheTermsSetting(t *testing.T) {
	page := manatalApplyPage(t)
	for _, tc := range []struct {
		name, page, jobID string
		terms, ok         bool
	}{
		{"the saved page", page, "3895774", true, true},
		{"terms not required", strings.Replace(page, `isTCPPRequired = "True"`, `isTCPPRequired = "False"`, 1), "3895774", false, true},
		// Without the job id there is no form to ask for; without the terms setting the form
		// would be stored either missing a box the page requires or carrying one it does not.
		{"no job id", strings.Replace(page, "selectedJobId", "otherJobId", 1), "", false, false},
		{"no terms setting", strings.Replace(page, "isTCPPRequired", "otherSetting", 1), "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(tc.page))
			if err != nil {
				t.Fatal(err)
			}
			jobID, terms, ok := readManatalApplyPage(doc)
			if jobID != tc.jobID || terms != tc.terms || ok != tc.ok {
				t.Errorf("readManatalApplyPage = %q, %v, %v; want %q, %v, %v", jobID, terms, ok, tc.jobID, tc.terms, tc.ok)
			}
		})
	}
}

// manatalTransport answers each URL with its own body or error, since a Manatal capture is two
// requests: the apply page, then the form endpoint.
type manatalTransport struct {
	bodies map[string]string
	errs   map[string]error
	got    []string
}

func (m *manatalTransport) GetHTML(_ context.Context, u string) (*html.Node, error) {
	m.got = append(m.got, u)
	if err := m.errs[u]; err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(m.bodies[u]))
}

func (m *manatalTransport) GetJSON(_ context.Context, u string, v any) error {
	m.got = append(m.got, u)
	if err := m.errs[u]; err != nil {
		return err
	}
	return json.Unmarshal([]byte(m.bodies[u]), v)
}

func (m *manatalTransport) PostJSONWithHeaders(context.Context, string, map[string]string, any, any) error {
	return errors.New("manatal capture makes no POST")
}

func manatalClaim() Claimed {
	return Claimed{Provider: "manatal", ExternalID: "example-tenant:W35YW87W", URL: manatalPostingURL}
}

// The page names the job id the form endpoint is keyed by; the posting URL and the external id
// carry only the posting's hash.
func TestManatalFetcherReadsTheJobIDOffTheApplyPage(t *testing.T) {
	tr := &manatalTransport{bodies: map[string]string{
		manatalApplyURL: manatalApplyPage(t),
		manatalFormURL:  manatalFormBody(t),
	}}
	form, err := Fetchers(tr)["manatal"].Fetch(t.Context(), manatalClaim())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tr.got, []string{manatalApplyURL, manatalFormURL}) {
		t.Errorf("requested %v, want the apply page then the form endpoint", tr.got)
	}
	if len(form.Fields) != 24 {
		t.Errorf("captured %d fields, want the 23 the endpoint lists and the terms box", len(form.Fields))
	}
}

// A closed posting answers 404 on either request, and is discarded rather than retried.
func TestManatalFetcherKeepsAGonePostingGone(t *testing.T) {
	for name, errs := range map[string]map[string]error{
		"apply page":    {manatalApplyURL: &goneErr{}},
		"form endpoint": {manatalFormURL: &goneErr{}},
	} {
		t.Run(name, func(t *testing.T) {
			tr := &manatalTransport{errs: errs, bodies: map[string]string{manatalApplyURL: manatalApplyPage(t)}}
			if _, err := Fetchers(tr)["manatal"].Fetch(t.Context(), manatalClaim()); !errors.Is(err, ErrPostingGone) {
				t.Errorf("err = %v, want ErrPostingGone", err)
			}
		})
	}
}

// None of these is stored: a URL that is not this posting's is not even fetched, and a page
// without the job id or an empty field list means the platform changed — stored, either would
// say this employer asks for nothing.
func TestManatalFetcherStoresNoFormItCouldNotRead(t *testing.T) {
	for _, tc := range []struct {
		name, url string
		bodies    map[string]string
		requests  int
	}{
		{"another posting's URL", "https://www.careers-page.com/example-tenant/job/OTHERHSH", nil, 0},
		{"no job id", manatalPostingURL, map[string]string{manatalApplyURL: "<html><body><p>nothing</p></body></html>"}, 1},
		{"empty form", manatalPostingURL, map[string]string{manatalApplyURL: manatalApplyPage(t), manatalFormURL: "[]"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := &manatalTransport{bodies: tc.bodies}
			claim := manatalClaim()
			claim.URL = tc.url
			if _, err := Fetchers(tr)["manatal"].Fetch(t.Context(), claim); err == nil || errors.Is(err, ErrPostingGone) {
				t.Errorf("err = %v, want an ordinary error", err)
			}
			if len(tr.got) != tc.requests {
				t.Errorf("requested %v, want %d requests", tr.got, tc.requests)
			}
		})
	}
}

// The apply page is derived from the posting's own URL and only from a careers-page.com
// posting whose hash is this posting's: a mismatch derives nothing rather than another
// posting's form.
func TestManatalFormURLDerivesTheApplyPage(t *testing.T) {
	for _, tc := range []struct{ url, hash, want string }{
		{manatalPostingURL, "W35YW87W", manatalApplyURL},
		{manatalPostingURL + "/", "W35YW87W", manatalApplyURL},
		{manatalPostingURL, "OTHERHSH", ""},
		{"http://www.careers-page.com/example-tenant/job/W35YW87W", "W35YW87W", ""},
		{"https://careers.example.com/example-tenant/job/W35YW87W", "W35YW87W", ""},
		{"https://www.careers-page.com/example-tenant/W35YW87W", "W35YW87W", ""},
		{"https://www.careers-page.com/example-tenant/job/W35YW87W/apply", "W35YW87W", ""},
		{"not a url %%", "W35YW87W", ""},
	} {
		got, ok := ManatalFormURL(tc.url, tc.hash)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("ManatalFormURL(%q, %q) = %q, %v; want %q", tc.url, tc.hash, got, ok, tc.want)
		}
	}
}

// The stored fixture is the parser's own output, so the display and count tests read what a
// live capture writes.
func TestManatalStoredFixtureIsTheParsedForm(t *testing.T) {
	want := FromManatal(loadManatalFields(t), true)
	if got := loadStoredForm(t, "manatal"); !manatalFieldsEqual(got.Fields, want.Fields) {
		t.Error("testdata/forms/manatal.json is not FromManatal(manatal_form.json): regenerate it from the parser")
	}
}

func manatalFieldsEqual(a, b []Field) bool {
	return slices.EqualFunc(a, b, func(x, y Field) bool {
		return x.ID == y.ID && x.Label == y.Label && x.Type == y.Type && x.RawType == y.RawType &&
			x.Required == y.Required && slices.Equal(x.Options, y.Options)
	})
}

// On the job page the built-in name, email and phone, the résumé and the profile link are the
// basics line; the tenant's relabelled "description" and every other field are its questions,
// and the terms box is neither.
func TestManatalDisplayFilesTheBuiltInsAmongTheBasics(t *testing.T) {
	d := loadStoredForm(t, "manatal").ForDisplay()

	if want := []string{"Full Name", "Email", "Phone", "Linkedin Profile URL", "Resume"}; !slices.Equal(d.Basics, want) {
		t.Errorf("basics = %v, want %v", d.Basics, want)
	}
	if n := len(d.Questions); n != 18 {
		t.Errorf("listed %d questions, want 18: %v", n, questionTexts(d))
	}
	if q := findQuestion(t, d, "Skills"); !q.Required {
		t.Errorf("the relabelled description = %+v, want a required question", q)
	}
	for _, q := range d.Questions {
		if strings.Contains(q.Text, "terms and conditions") {
			t.Errorf("the terms box reached the questions: %q", q.Text)
		}
	}
}
