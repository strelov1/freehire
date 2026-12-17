package atsapply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/platform/json"
)

// Manatal has no chromedp path and no captcha on its apply page, so it is submitted through the
// cloud agent, from the schema its form endpoint publishes.
func TestManatalGoesThroughTheCloudAgent(t *testing.T) {
	if fillProviders["manatal"] {
		t.Error("manatal is a fill provider; no chromedp DOM-fill path was built for it")
	}
	if !browserUseProviders["manatal"] || !browserUseEligible("manatal", Plan{}) {
		t.Error("manatal is not routed to the cloud agent, so it would park instead of being submitted")
	}
}

// The agent opens the apply page, which is not the posting URL: the posting page only links to
// it.
func TestCloudAgentIsSentTheManatalApplyPage(t *testing.T) {
	got, err := agentTargetURL(autoapply.Claimed{
		Provider:   "manatal",
		ExternalID: "example-tenant:W35YW87W",
		JobURL:     "https://www.careers-page.com/example-tenant/job/W35YW87W",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://www.careers-page.com/example-tenant/job/W35YW87W/apply"; got != want {
		t.Errorf("agentTargetURL = %q, want %q", got, want)
	}
	if _, err := agentTargetURL(autoapply.Claimed{
		Provider:   "manatal",
		ExternalID: "example-tenant:W35YW87W",
		JobURL:     "https://www.careers-page.com/example-tenant/job/OTHERHSH",
	}); err == nil {
		t.Error("agentTargetURL derived a page from a URL that is not this posting's")
	}
}

// loadManatalForm is the real form the applyform fixtures carry, captured as the live fetcher
// captures it: the endpoint's fields and the terms box its tenant requires.
func loadManatalForm(t *testing.T) applyform.Form {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "ingest", "applyform", "testdata", "forms", "manatal_form.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fields []applyform.ManatalField
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	return applyform.FromManatal(fields, true)
}

func manatalAnswers() map[string]string {
	return map[string]string{
		"full_name": "Ada Lovelace", "email": "ada@example.com", "phone": "+15550100",
		"notice_period": "30 days", "desired_salary": "120000 USD/year", "privacy_consent": "yes",
	}
}

// The built-ins resolve by slug, whatever the tenant labels them, and nothing the candidate did
// not state is filled: the tenant's own questions park.
func TestManatalFormResolvesTheBuiltInsBySlug(t *testing.T) {
	merged := mergedFromAPIOnly(loadManatalForm(t))
	answers := manatalAnswers()

	for id, want := range map[string]string{
		"full_name": "Ada Lovelace", "email": "ada@example.com", "phone_number": "+15550100",
		applyform.ManatalNoticePeriodID: "30 00:00:00",
		"expected_salary":               "120000 USD/year",
		applyform.ManatalTermsID:        "yes",
	} {
		got, reason, ok := resolveOne(mergedField(t, merged, id), answers, false, Facts{})
		if !ok || got.Value != want {
			t.Errorf("%s resolved to %+v (%s), %v; want %q", id, got, reason, ok, want)
		}
	}
	if _, _, ok := resolveOne(mergedField(t, merged, "resume"), answers, true, Facts{}); !ok {
		t.Error("the résumé did not resolve with an approved CV")
	}
	for _, id := range []string{"description", "familiarwiththeconceptofequitybasedcompensation", "1398428", "current_salary"} {
		if got, _, ok := resolveOne(mergedField(t, merged, id), answers, false, Facts{}); ok {
			t.Errorf("%s resolved to %+v, an answer the candidate never gave", id, got)
		}
	}
	if Resolve(merged, answers, true).FullyResolved() {
		t.Error("a form with unanswered required questions resolved fully")
	}
}

// The notice-period select submits durations. A stated count of days is matched on the duration
// it stands for — "0 days" is the option labelled "Immediately" — and a count it does not offer
// parks rather than being rounded into another notice.
func TestManatalNoticePeriodMatchesTheDurationItStandsFor(t *testing.T) {
	f := mergedField(t, mergedFromAPIOnly(loadManatalForm(t)), applyform.ManatalNoticePeriodID)
	for stated, want := range map[string]string{"0 days": "0", "30 days": "30 00:00:00", "120 days": "120 00:00:00", "Immediately": "0"} {
		got, reason, ok := resolveOne(f, map[string]string{"notice_period": stated}, false, Facts{})
		if !ok || got.Value != want {
			t.Errorf("notice %q resolved to %+v (%s), %v; want %q", stated, got, reason, ok, want)
		}
	}
	for _, stated := range []string{"14 days", "2 weeks"} {
		if got, _, ok := resolveOne(f, map[string]string{"notice_period": stated}, false, Facts{}); ok {
			t.Errorf("notice %q resolved to %+v, an option it does not say", stated, got)
		}
	}
	// Only Manatal's select is matched by duration: another form's "0 days" stays its own text.
	other := MergedField{ID: "notice", Label: "Notice period", Kind: "select", Required: true, Options: f.Options}
	key, ok := matchBankAnswerKey(other)
	if !ok {
		t.Fatal("the other form's notice question has no bank key")
	}
	if got, _, ok := resolveOne(other, map[string]string{key: "0 days"}, false, Facts{}); ok {
		t.Errorf("a select of another form matched %+v by Manatal's durations", got)
	}
}

// The salary figure goes with the currency and pay period the stated salary names, because the
// selects beside it start on the platform's first currency and on Hourly. A salary without one
// of each — or that is not one figure — parks, with a reason that says what is missing.
func TestManatalSalaryResolvesOnlyWithItsCurrencyAndPayPeriod(t *testing.T) {
	f := mergedField(t, mergedFromAPIOnly(loadManatalForm(t)), "expected_salary")
	for _, stated := range []string{"120000", "120000 USD", "120000 per year", "120000 USD/year or 9000 EUR/month", "100k USD/year"} {
		_, reason, ok := resolveOne(f, map[string]string{"desired_salary": stated}, false, Facts{})
		if ok {
			t.Errorf("salary %q resolved without one currency, one pay period and one figure", stated)
		} else if !strings.Contains(reason, "120000 USD/year") {
			t.Errorf("salary %q parked for %q, want a reason showing the shape it takes", stated, reason)
		}
	}
	// The label's own pay period still rules out a figure stated for another.
	monthly := f
	monthly.Label = "Expected Monthly Salary"
	if got, _, ok := resolveOne(monthly, map[string]string{"desired_salary": "120000 USD/year"}, false, Facts{}); ok {
		t.Errorf("a yearly salary answered a monthly question: %+v", got)
	}
	// The rule is Manatal's: another form's salary field takes a figure without its units.
	plain := MergedField{ID: "desired_salary", Label: "Expected salary", Kind: "number", Required: true}
	if _, reason, ok := resolveOne(plain, map[string]string{"desired_salary": "120000"}, false, Facts{}); !ok {
		t.Errorf("another form's salary parked: %s", reason)
	}
}

// The candidate answers a parked salary with its units into the bank. The profile's bare
// figure comes first in the keys, so taking it would park the same question again and again.
func TestManatalSalaryTakesACompleteBankedAnswerOverABareProfileFigure(t *testing.T) {
	f := mergedField(t, mergedFromAPIOnly(loadManatalForm(t)), "expected_salary")
	bankKey, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the salary question has no bank key")
	}
	got, reason, ok := resolveOne(f, map[string]string{"desired_salary": "120000", bankKey: "130000 EUR/year"}, false, Facts{})
	if !ok || got.Value != "130000 EUR/year" {
		t.Errorf("resolved %+v (%s), want the banked 130000 EUR/year", got, reason)
	}
	// With no complete answer anywhere, the reason still names the first one stated.
	_, reason, ok = resolveOne(f, map[string]string{"desired_salary": "120000", bankKey: "130000 EUR"}, false, Facts{})
	if ok || !strings.Contains(reason, `"120000"`) {
		t.Errorf("two answers without units: ok=%v, reason %q, want a park naming the profile's 120000", ok, reason)
	}
}

// The agent is told the figure and what to choose in the two selects beside it, by the labels
// the page shows; told only the figure, it would leave them on the first currency and Hourly.
func TestManatalSalaryTaskNamesTheCurrencyAndPayPeriod(t *testing.T) {
	merged := mergedFromAPIOnly(loadManatalForm(t))
	plan := Resolve(merged, manatalAnswers(), true)

	task := buildTask(buildTaskInput{Plan: plan, Merged: merged, ApplyURL: "https://www.careers-page.com/example-tenant/job/W35YW87W/apply", Answers: manatalAnswers()})

	want := `- "Expected CTC" (id "expected_salary"): 120000 — and in the two selects beside this figure, which belong to this same field, choose the currency whose code is USD and the pay period "Yearly"; if either select does not offer that, park`
	if !strings.Contains(task, want) {
		t.Errorf("task lacks the salary line\n%s\n---\n%s", want, task)
	}
	if !strings.Contains(task, `(id "current_notice_period"): 30 00:00:00 (the option labelled "30 days")`) {
		t.Error("the notice period is not named by the option it submits")
	}
}

// Tenants relabel the salary ("Expected CTC", "Expectativas de honorarios"), so the model is
// kept off it by id, and CTC is pay wherever it is asked.
func TestManatalSalaryIsNeverDrafted(t *testing.T) {
	f := mergedField(t, mergedFromAPIOnly(loadManatalForm(t)), "expected_salary")
	f.Label = "Expectativas de honorarios"
	if draftable(f) {
		t.Error("the model may draft a Manatal salary, which would be read in the selects' starting currency and period")
	}
	for _, label := range []string{"Fixed Component of Current CTC in INR", "Expected CTC", "CTC in Lakh"} {
		if !isSensitiveLabel(label) {
			t.Errorf("isSensitiveLabel(%q) = false; CTC is pay", label)
		}
	}
}

// A notice period the select does not offer stays the candidate's to correct. Neither model
// path may answer it: drafting would invent one, and mapping the stated "14 days" onto the
// offered options would round it to a duration the candidate never gave.
func TestManatalNoticePeriodNeverReachesTheModel(t *testing.T) {
	notice := mergedField(t, mergedFromAPIOnly(loadManatalForm(t)), applyform.ManatalNoticePeriodID)
	topic, _ := bankTopicKeyForTest(t, questionText(notice))
	drafter := &fakeDrafter{answer: "10 days", ok: true}

	for name, answers := range map[string]map[string]string{
		"stated in the profile": {"notice_period": "14 days"},
		"stated and banked":     {"notice_period": "14 days", topic: "14 days"},
		"unstated":              {},
	} {
		plan, err := ResolveWithDrafting(t.Context(), []MergedField{notice}, answers, drafter, GroundingContext{}, false, nil, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Fields) != 0 || len(drafter.calls) != 0 {
			t.Errorf("%s: plan = %+v after drafter calls %v; want it parked with no model call", name, plan.Fields, drafter.calls)
		}
	}
}

// The terms box is the condition of applying: ticked from the candidate's standing consent,
// and left to the candidate without it.
func TestManatalTermsBoxTicksFromThePrivacyConsent(t *testing.T) {
	f := mergedField(t, mergedFromAPIOnly(loadManatalForm(t)), applyform.ManatalTermsID)
	if got, _, ok := resolveOne(f, map[string]string{"privacy_consent": "yes"}, false, Facts{}); !ok || got.Value != "yes" {
		t.Errorf("terms box resolved to %+v, %v; want ticked", got, ok)
	}
	if got, _, ok := resolveOne(f, map[string]string{}, false, Facts{}); ok {
		t.Errorf("terms box ticked without the candidate's consent: %+v", got)
	}
}
