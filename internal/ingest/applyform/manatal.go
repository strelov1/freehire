package applyform

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// Manatal serves every tenant's career page from careers-page.com. Its apply page is a Vue form
// (static/career_page/js/application-form.js) that loads its questions as JSON from
// /api/v1.0/jobs/<id>/application-form/, keyed by a numeric job id that only the apply page
// carries: the posting URL and the external id hold the posting's hash instead. A capture is
// therefore two requests — the page, for that id and for whether the terms box is required,
// then the questions — and this file reads the JSON the way that page renders it.

// ManatalField is one entry of a Manatal application form, as the form endpoint returns it.
type ManatalField struct {
	ID       int64  `json:"id"`
	Label    string `json:"label"`
	Required bool   `json:"is_required"`
	// FieldType is the kind of entry: "candidate_field" (one of the tenant's candidate-record
	// fields, built in or its own), "resume", "attachment", "social_media", "educations",
	// "experiences", or "other" (a question written for this job only).
	FieldType string `json:"field_type"`
	// Slug, ClientType and Choices describe a candidate field: its key in the tenant's
	// candidate record, its kind, and its choices. The endpoint fills Choices with a
	// placeholder ("Option 1") on kinds that offer none, so it is read only for the choice
	// kinds, as the page does.
	Slug       string   `json:"client_field_slug"`
	ClientType string   `json:"client_field_field_type"`
	Choices    []string `json:"client_field_answer_choices"`
	// ResponseType is the shape of the answer. It decides the control of every entry the page
	// does not render by its kind, its slug or its choice kind.
	ResponseType string `json:"response_type"`
}

// FromManatal captures a Manatal application form: the endpoint's fields in the order the page
// renders them (the array's own order), and the terms box when the tenant requires it.
//
// A field is named by what it is to the platform rather than by the numeric id the page
// submits it under, which is unique to one job's form and says nothing. A candidate field is
// named by its slug, its key in the tenant's candidate record — the one name that survives the
// tenant relabelling it: full_name stays full_name under "Imię i Nazwisko" or "Candidate
// Owner", and the built-in "description" is the cover letter under one label and "Skills"
// under another. The résumé is named by its kind, as a form carries one. Every other entry
// has only its numeric id. Nothing here submits to the endpoint, and the cloud agent finds a
// control by its label.
func FromManatal(fields []ManatalField, termsRequired bool) Form {
	form := Form{Provider: "manatal"}
	for _, f := range fields {
		field := Field{ID: manatalFieldID(f), Label: strings.TrimSpace(f.Label), Required: f.Required}
		field.Type, field.RawType, field.Options = manatalControl(f)
		form.Fields = append(form.Fields, field)
	}
	if termsRequired {
		form.Fields = append(form.Fields, Field{
			ID:       ManatalTermsID,
			Label:    "I agree to the terms and conditions & privacy policy",
			Type:     TypeBoolean,
			RawType:  ManatalTermsID,
			Required: true,
		})
	}
	return form
}

// ManatalTermsID names the terms-and-privacy box the page adds under the questions when the
// tenant requires it (`isTCPPRequired`). The form endpoint never lists it, yet the page will
// not submit unticked, so the capture adds it under the page's own input name.
const ManatalTermsID = "terms_and_condition"

func manatalFieldID(f ManatalField) string {
	switch {
	case f.FieldType == "candidate_field" && f.Slug != "":
		return f.Slug
	case f.FieldType == "resume":
		return "resume"
	}
	return strconv.FormatInt(f.ID, 10)
}

// manatalControl decides a field's control the way the page's template does, in its order:
// the entry kinds with a widget of their own, then the candidate fields it renders by slug,
// then the choice kinds, and last the answer shape. RawType is the word that decided.
func manatalControl(f ManatalField) (FieldType, string, []Option) {
	switch f.FieldType {
	case "resume", "attachment":
		return TypeFile, f.FieldType, nil
	case "social_media":
		return TypeText, f.FieldType, nil
	case "educations", "experiences":
		// A repeatable history (a school, a degree and dates per entry) rather than one
		// answer; nothing in the vocabulary describes it, so it gets no type.
		return "", f.FieldType, nil
	case "candidate_field":
		if c, ok := manatalSlugControls[f.Slug]; ok {
			return c.typ, f.Slug, slices.Clone(c.options)
		}
		switch f.ClientType {
		case "dropdown", "multiple_choice":
			return TypeSelect, f.ClientType, manatalChoices(f.Choices)
		case "multiple_select_dropdown", "checkbox":
			return TypeMultiSelect, f.ClientType, manatalChoices(f.Choices)
		}
	}
	return manatalResponseTypes[f.ResponseType], f.ResponseType, nil
}

// manatalResponseTypes maps an answer shape onto the vocabulary for every entry the page
// renders by shape: a text input, a number input, a checkbox, a textarea, and a date picker.
// A shape not listed yields no type (the dict-only rule).
var manatalResponseTypes = map[string]FieldType{
	"char":     TypeText,
	"integer":  TypeNumber,
	"boolean":  TypeBoolean,
	"longtext": TypeTextarea,
	"datetime": TypeDate,
}

// manatalChoices is a choice field's options. The page submits the choice's own text.
func manatalChoices(choices []string) []Option {
	opts := make([]Option, 0, len(choices))
	for _, c := range choices {
		opts = append(opts, Option{Label: c, Value: c})
	}
	return opts
}

// manatalSlugControls are the built-in candidate fields the page renders by slug, whatever kind
// the endpoint reports for them ("text" for the notice period and gender). The options are
// the page's own constants (application-form.js, read 2026-12-16), since the endpoint sends
// none. Nationalities, languages and industries are multi-selects whose options the page loads
// from further endpoints, which a capture does not fetch.
//
// The salary fields are a number input with two selects beside it; see ManatalSalaryFields.
var manatalSlugControls = map[string]struct {
	typ     FieldType
	options []Option
}{
	"current_salary":      {typ: TypeNumber},
	"expected_salary":     {typ: TypeNumber},
	"gender":              {typ: TypeSelect, options: []Option{{Label: "Male", Value: "male"}, {Label: "Female", Value: "female"}, {Label: "Other", Value: "other"}}},
	ManatalNoticePeriodID: {typ: TypeSelect, options: manatalNoticePeriods()},
	"years_of_experience": {typ: TypeSelect, options: manatalYearsOfExperience()},
	"nationalities":       {typ: TypeMultiSelect},
	"languages":           {typ: TypeMultiSelect},
	"industries":          {typ: TypeMultiSelect},
}

// ManatalNoticePeriodID is the built-in notice-period field's slug. Its select is rendered
// whatever the tenant labels it ("Notice Period", "Available from", "Onboarding Date").
const ManatalNoticePeriodID = "current_notice_period"

// ManatalNoticePeriodValue is what the notice-period select submits for a number of days: a
// duration, "0" for Immediately and "<days> 00:00:00" otherwise. It offers 0 to 120 days in
// tens and "120+ days" (121), so most counts have no option.
func ManatalNoticePeriodValue(days int) string {
	if days == 0 {
		return "0"
	}
	return strconv.Itoa(days) + " 00:00:00"
}

func manatalNoticePeriods() []Option {
	opts := []Option{{Label: "Immediately", Value: ManatalNoticePeriodValue(0)}}
	for days := 10; days <= 120; days += 10 {
		opts = append(opts, Option{Label: strconv.Itoa(days) + " days", Value: ManatalNoticePeriodValue(days)})
	}
	return append(opts, Option{Label: "120+ days", Value: ManatalNoticePeriodValue(121)})
}

func manatalYearsOfExperience() []Option {
	opts := []Option{{Label: "No experience", Value: "0"}}
	for years := 1; years <= 20; years++ {
		opts = append(opts, Option{Label: strconv.Itoa(years) + "+ year", Value: strconv.Itoa(years)})
	}
	return opts
}

// ManatalSalaryFields are the salary fields whose number input the page flanks with a currency
// select and a pay-period select. Both start on a value — the first currency the platform
// lists and Hourly — so a figure entered without setting them is read in those. Exported for
// internal/api/atsapply, which hands the agent all three or parks.
var ManatalSalaryFields = map[string]bool{"current_salary": true, "expected_salary": true}

// ManatalPayPeriods are the pay-period select's options: the value it submits and the label it
// shows.
var ManatalPayPeriods = map[string]string{
	"hour": "Hourly", "day": "Daily", "week": "Weekly", "month": "Monthly", "year": "Yearly",
}

// manatalHost serves every Manatal career page, its apply pages and its form endpoint.
const manatalHost = "www.careers-page.com"

// manatalFormEndpoint returns a job's form fields, keyed by the job's numeric id.
const manatalFormEndpoint = "https://" + manatalHost + "/api/v1.0/jobs/%s/application-form/"

// manatalPostingPath matches a posting's path: /<tenant>/job/<hash>.
var manatalPostingPath = regexp.MustCompile(`^/([^/]+)/job/([^/]+)/?$`)

// ManatalFormURL derives the apply page from the posting's own URL: /<tenant>/job/<hash>/apply
// on careers-page.com. The path must be a posting's and its hash the one handed in; anything
// else derives no address rather than opening another posting's form. Exported because
// internal/api/atsapply sends the cloud agent to the same page (agentTargetURL).
func ManatalFormURL(postingURL, hash string) (string, bool) {
	u, err := url.Parse(postingURL)
	if err != nil || u.Scheme != "https" || u.Host != manatalHost {
		return "", false
	}
	m := manatalPostingPath.FindStringSubmatch(u.Path)
	if m == nil || m[2] != hash {
		return "", false
	}
	return (&url.URL{Scheme: "https", Host: manatalHost, Path: "/" + m[1] + "/job/" + hash + "/apply"}).String(), true
}

// manatalPageConsts are the apply page's inline constants the form script starts from.
var (
	manatalJobIDConst = regexp.MustCompile(`\bconst\s+selectedJobId\s*=\s*"([0-9]+)"`)
	manatalTermsConst = regexp.MustCompile(`\bconst\s+isTCPPRequired\s*=\s*"([A-Za-z]+)"`)
)

// readManatalApplyPage reads the job id and whether the terms box is required from the apply
// page's inline script. Both must be there: a page without them is not the apply page this
// file was written against, and guessing either would store a wrong form.
func readManatalApplyPage(doc *html.Node) (jobID string, termsRequired, ok bool) {
	for _, n := range descendants(doc) {
		if n.Data != "script" || attr(n, "src") != "" {
			continue
		}
		text := textOf(n)
		id, terms := manatalJobIDConst.FindStringSubmatch(text), manatalTermsConst.FindStringSubmatch(text)
		if id == nil || terms == nil {
			continue
		}
		// The page's own test (application-form.js): anything but "False" requires the box.
		return id[1], terms[1] != "False", true
	}
	return "", false, false
}

type manatalFetcher struct{ http Transport }

func (m manatalFetcher) Fetch(ctx context.Context, c Claimed) (Form, error) {
	_, hash, _ := splitBoardPosting(c.ExternalID)
	pageURL, ok := ManatalFormURL(c.URL, hash)
	if !ok {
		return Form{}, fmt.Errorf("manatal: posting %s: its URL is not a careers-page.com /job/%s posting, so no apply page was derived", c.ExternalID, hash)
	}
	doc, err := m.http.GetHTML(ctx, pageURL)
	if err != nil {
		return Form{}, fmt.Errorf("manatal: fetch apply page for %s: %w", c.ExternalID, asGone(err))
	}
	jobID, termsRequired, ok := readManatalApplyPage(doc)
	if !ok {
		return Form{}, fmt.Errorf("manatal: no job id on the apply page for posting %s", c.ExternalID)
	}
	var fields []ManatalField
	if err := m.http.GetJSON(ctx, fmt.Sprintf(manatalFormEndpoint, jobID), &fields); err != nil {
		return Form{}, fmt.Errorf("manatal: fetch form for %s (job %s): %w", c.ExternalID, jobID, asGone(err))
	}
	// Every application takes at least a name and an email, so an empty list means the
	// endpoint changed rather than that this employer asks for nothing — and storing it would
	// say the opposite.
	if len(fields) == 0 {
		return Form{}, fmt.Errorf("manatal: the form endpoint listed no fields for posting %s (job %s)", c.ExternalID, jobID)
	}
	return FromManatal(fields, termsRequired), nil
}
