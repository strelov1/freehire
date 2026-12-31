package atsapply

import (
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// A trimmed stand-in for what Greenhouse's job-board app renders, with invented values: the
// controls it marks required only with aria-required, the phone's country picker, the
// education and employment blocks, and the consent box it draws after the page loads.
const greenhouseLiveShapeHTML = `<html><body>
<form id="application-form">
  <label for="first_name">First Name<span aria-hidden="true">*</span></label>
  <input id="first_name" aria-required="true" type="text">
  <fieldset class="phone-input">
    <div class="phone-input__country"><label id="country-label" for="country">Country<span aria-hidden="true">*</span></label>
      <input id="country" type="text" role="combobox" aria-required="true">
      <input required="" tabindex="-1" aria-hidden="true" value=""></div>
    <input id="phone" type="tel" aria-required="true">
  </fieldset>
  <label for="nickname">Nickname</label>
  <input id="nickname" aria-required="false" type="text">
  <div class="education--container"><div class="education--form">
    <label for="school--0">School<span aria-hidden="true">*</span></label>
    <input id="school--0" type="text" role="combobox" aria-required="true">
    <label for="start-month--0">Start date month<span aria-hidden="true">*</span></label>
    <input id="start-month--0" type="text" role="combobox" aria-required="true">
    <label for="start-year--0">Start date year<span aria-hidden="true">*</span></label>
    <input id="start-year--0" type="number" aria-required="true">
  </div></div>
  <div class="employment--container"><div class="employment-form">
    <label for="start-date-month-0">Start date month</label>
    <input id="start-date-month-0" type="text" role="combobox" aria-required="false">
  </div></div>
  <div class="checkbox" id="gdpr_demographic_data_consent_given"><div class="checkbox__wrapper">
    <input aria-required="true" required="" type="checkbox" id="gdpr_demographic_data_consent_given_1" name="gdpr_demographic_data_consent_given" value="1">
    <label for="gdpr_demographic_data_consent_given_1">By checking this box, I consent to Acme processing my survey responses.<span class="required">*</span></label>
  </div></div>
  <fieldset id="gdpr_consent_given">
    <input required="" type="checkbox" id="gdpr_consent_given_1" name="gdpr_consent_given" value="1">
    <label for="gdpr_consent_given_1">By checking this box, I agree to allow Acme to process my personal data.</label>
  </fieldset>
  <input id="gender_1" name="gender" type="checkbox" value="1"><label for="gender_1">Female</label>
  <input id="gender_2" name="gender" type="checkbox" value="2"><label for="gender_2">Male</label>
</form>
</body></html>`

func scanLiveShape(t *testing.T) map[string]DOMField {
	t.Helper()
	fields, err := ScanForm(greenhouseLiveShapeHTML, greenhouseTestLayout())
	if err != nil {
		t.Fatalf("ScanForm: %v", err)
	}
	byID := map[string]DOMField{}
	for _, f := range fields {
		key := f.ID
		if key == "" {
			key = f.Name
		}
		byID[key] = f
	}
	return byID
}

func TestScanForm_AriaRequiredIsRequired(t *testing.T) {
	byID := scanLiveShape(t)
	for _, id := range []string{"first_name", "country", "school--0", "start-month--0", "start-year--0", "gdpr_demographic_data_consent_given"} {
		if !byID[id].Required {
			t.Errorf("%s = %+v, want required", id, byID[id])
		}
	}
	for _, id := range []string{"nickname", "start-date-month-0"} {
		if byID[id].Required {
			t.Errorf("%s = %+v, want optional", id, byID[id])
		}
	}
}

func TestScanForm_ReadsThePageLabels(t *testing.T) {
	byID := scanLiveShape(t)
	want := map[string]string{
		"first_name": "First Name",
		// Keyed apart from the "Country" other forms ask, which means where the candidate lives.
		"country":                             "Phone country code",
		"nickname":                            "Nickname",
		"school--0":                           "Education: School",
		"start-month--0":                      "Education: Start month",
		"start-year--0":                       "Education: Start year",
		"start-date-month-0":                  "Employment: Start month",
		"gdpr_demographic_data_consent_given": "By checking this box, I consent to Acme processing my survey responses.",
		"gdpr_consent_given":                  "By checking this box, I agree to allow Acme to process my personal data.",
		// A group of several boxes has no one label: the box texts are its answers.
		"gender": "",
	}
	for id, label := range want {
		if got := byID[id].Label; got != label {
			t.Errorf("%s label = %q, want %q", id, got, label)
		}
	}
}

func TestScanForm_LeverKeepsNoPageLabels(t *testing.T) {
	const page = `<html><body><form id="application-form"><label for="n">Name</label><input id="n" name="name" required></form></body></html>`
	layout, _ := layoutFor("lever")
	fields, err := ScanForm(page, layout)
	if err != nil {
		t.Fatalf("ScanForm: %v", err)
	}
	if len(fields) != 1 || fields[0].Label != "" {
		t.Errorf("fields = %+v, want one unlabelled: Lever's labels come from its own capture", fields)
	}
}

func TestReconcile_ADOMOnlyFieldTakesThePageLabel(t *testing.T) {
	merged := Reconcile([]DOMField{{ID: "country", Kind: "text", Required: true, Label: "Country"}}, applyform.Form{})
	if len(merged) != 1 || merged[0].Label != "Country" {
		t.Errorf("merged = %+v, want the page's label", merged)
	}
}

func TestReconcile_TheSchemaLabelWinsOverThePageLabel(t *testing.T) {
	api := applyform.Form{Fields: []applyform.Field{{ID: "question_1", Label: "Why us?"}}}
	merged := Reconcile([]DOMField{{ID: "question_1", Kind: "text", Label: "Why us? (page)"}}, api)
	if len(merged) != 1 || merged[0].Label != "Why us?" {
		t.Errorf("merged = %+v, want the schema's label", merged)
	}
}

// A lone consent box is a yes/no tick: its HTML value "1" is not an answer a person types.
func TestReconcile_ALoneLabelledCheckboxTakesAPlainAnswer(t *testing.T) {
	merged := Reconcile([]DOMField{{Name: "gdpr_consent_given", Kind: "checkbox_group", Multi: true, Required: true,
		Options: []string{"1"}, Label: "I consent."}}, applyform.Form{})
	if len(merged) != 1 || len(merged[0].Options) != 0 || merged[0].Multi {
		t.Errorf("merged = %+v, want one tick box without options", merged)
	}
}

func TestReconcile_AGroupOfBoxesKeepsItsOptions(t *testing.T) {
	merged := Reconcile([]DOMField{{Name: "gender", Kind: "checkbox_group", Multi: true, Options: []string{"1", "2"}}}, applyform.Form{})
	if got := merged[0].Options; !slices.EqualFunc(got, []string{"1", "2"}, func(o applyform.Option, v string) bool { return o.Value == v }) {
		t.Errorf("options = %+v, want both", got)
	}
}

// The whole way from the page to the plan: the consent box that states a privacy consent is
// ticked under the standing consent, the survey one is left to the candidate, and the fields
// no fact answers are asked.
func TestGreenhouseLiveShape_ResolvesFromFactsAndAsksTheRest(t *testing.T) {
	dom, err := ScanForm(greenhouseLiveShapeHTML, greenhouseTestLayout())
	if err != nil {
		t.Fatalf("ScanForm: %v", err)
	}
	plan := Resolve(Reconcile(dom, applyform.Form{}), map[string]string{
		"first_name": "Ada", "phone": "+351 912 000 000", "location": "Lisbon, Portugal", "privacy_consent": "yes",
	}, true)

	values := map[string]string{}
	for _, f := range plan.Fields {
		values[f.ID] = f.Value
	}
	if values["country"] != "Portugal" {
		t.Errorf("country = %q, want Portugal from the phone's dialling code", values["country"])
	}
	if values["gdpr_consent_given"] != "yes" {
		t.Errorf("privacy consent = %q, want ticked", values["gdpr_consent_given"])
	}
	var asked []string
	for _, u := range plan.Unmapped {
		asked = append(asked, u.Label)
	}
	want := []string{"Education: School", "Education: Start month", "Education: Start year",
		"By checking this box, I consent to Acme processing my survey responses."}
	if !slices.Equal(asked, want) {
		t.Errorf("asked = %q, want %q", asked, want)
	}
}

// Nothing may draft what only the page names: before the scan read its label nothing did, and
// no list of sensitive words has classified it.
func TestDraftable_NotAFieldOnlyThePageNames(t *testing.T) {
	dom := []DOMField{
		{ID: "country", Kind: "text", Required: true, Label: "Country", Section: sectionPhoneCountry},
		{ID: "school--0", Kind: "text", Required: true, Label: "Education: School", Section: sectionEducation},
		{ID: "title-0", Kind: "text", Required: true, Label: "Employment: Title", Section: sectionEmployment},
		{ID: "hispanic_ethnicity", Kind: "text", Required: true, Label: "Are you Hispanic/Latino?"},
	}
	for _, f := range Reconcile(dom, applyform.Form{}) {
		if draftable(f) {
			t.Errorf("draftable(%s) = true, want the question to go to the candidate", f.ID)
		}
	}
}
