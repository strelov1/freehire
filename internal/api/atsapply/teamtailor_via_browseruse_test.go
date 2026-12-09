package atsapply

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"golang.org/x/net/html"
)

// Teamtailor has no chromedp DOM-fill path and no captcha measured on its apply page, so it
// is submitted through the cloud agent like Ashby and Workable: its schema-only Reconcile
// already yields a resolvable Plan.
func TestTeamtailorGoesThroughTheCloudAgent(t *testing.T) {
	if fillProviders["teamtailor"] {
		t.Error("teamtailor is a fill provider; no chromedp DOM-fill path was built for it")
	}
	if !browserUseProviders["teamtailor"] {
		t.Error("teamtailor is not routed to the cloud agent, so it would park instead of being submitted")
	}
	if !browserUseEligible("teamtailor", Plan{}) {
		t.Error("browserUseEligible(teamtailor) = false, want true")
	}
}

// The agent is told which page to open, and for Teamtailor that is not the posting URL: the
// form is the posting plus /applications/new, on the posting's own host. The board in the
// external id is the tenant and would send the agent to the wrong site for an employer on a
// custom domain.
func TestCloudAgentIsSentTheTeamtailorFormsOwnPage(t *testing.T) {
	got, err := agentTargetURL(autoapply.Claimed{
		Provider:   "teamtailor",
		ExternalID: "some-tenant.teamtailor.com:578723",
		JobURL:     "https://careers.example.com/jobs/578723-store-manager-north-side",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://careers.example.com/jobs/578723/applications/new"; got != want {
		t.Errorf("agentTargetURL = %q, want %q", got, want)
	}
}

// A posting whose stored URL is not this posting's has no derivable form page, so the agent
// is refused rather than sent to some other page.
func TestCloudAgentIsRefusedATeamtailorPostingWithAMismatchedURL(t *testing.T) {
	_, err := agentTargetURL(autoapply.Claimed{
		Provider:   "teamtailor",
		ExternalID: "acme.teamtailor.com:8811037",
		JobURL:     "https://acme.teamtailor.com/jobs/9999999-other-job",
	})
	if err == nil {
		t.Error("agentTargetURL returned no error for a URL that is not this posting's")
	}
}

func loadTeamtailorForm(t *testing.T) applyform.Form {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "ingest", "applyform", "testdata", "forms", "teamtailor.html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := html.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return applyform.FromTeamtailor(doc)
}

func mergedField(t *testing.T, merged []MergedField, id string) MergedField {
	t.Helper()
	for _, f := range merged {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no merged field %q", id)
	return MergedField{}
}

// The real form, resolved against a candidate's known answers. The standard fields resolve
// from the identity facts; every employer question the candidate has not answered is
// unmapped and parks — including the yes/no ones, which must never be answered from thin air.
func TestTeamtailorFormResolvesWithoutGuessing(t *testing.T) {
	merged := mergedFromAPIOnly(loadTeamtailorForm(t))
	answers := map[string]string{
		"first_name": "Ada", "last_name": "Lovelace", "email": "ada@example.com", "phone": "+15550100",
	}

	plan := Resolve(merged, answers, false)

	// Exact values, not just non-empty ones: a first/last-name mapping swapped would otherwise
	// pass and hand the agent the wrong name on every application.
	for id, want := range map[string]string{
		"candidate[first_name]": "Ada", "candidate[last_name]": "Lovelace",
		"candidate[email]": "ada@example.com", "candidate[phone]": "+15550100",
	} {
		f := mergedField(t, merged, id)
		got, _, ok := resolveOne(f, answers, false, Facts{})
		if !ok || got.Value != want {
			t.Errorf("%s resolved to %+v, %v; want %q", id, got, ok, want)
		}
	}
	for _, id := range []string{"candidate[answers_attributes][0][boolean]", "candidate[answers_attributes][5][choice]", "candidate[answers_attributes][7][text]"} {
		f := mergedField(t, merged, id)
		if _, reason, ok := resolveOne(f, answers, false, Facts{}); ok {
			t.Errorf("%s resolved to an answer the candidate never gave", id)
		} else if !strings.Contains(reason, "not stated") && !strings.Contains(reason, "no known answer source") {
			t.Errorf("%s parked for %q, want an unanswered-question park", id, reason)
		}
	}
	if plan.FullyResolved() {
		t.Error("a form with thirteen unanswered employer questions resolved fully")
	}
}

// A consent box's one offered value is what the platform expects when it is ticked. Ticking
// it with a "yes" of our own would submit nothing, and an application that looks sent but
// carries no consent is worse than a parked one.
func TestTeamtailorConsentTicksWithItsOwnSubmitValue(t *testing.T) {
	merged := mergedFromAPIOnly(loadTeamtailorForm(t))
	f := mergedField(t, merged, "candidate[consent_given_sms]")
	if got, _, ok := resolveOne(f, map[string]string{"privacy_consent": "yes"}, false, Facts{}); ok {
		t.Errorf("the SMS opt-in was ticked from a privacy consent: %+v — it is a marketing opt-in, not the condition of applying", got)
	}
	if f.Options[0].Value != "1" {
		t.Errorf("consent option value = %q, want the box's own submit value", f.Options[0].Value)
	}
}

// A yes/no question the candidate HAS answered resolves onto the offered alternative's
// submit value, and an answer that matches neither parks.
func TestTeamtailorYesNoMapsAKnownAnswerOntoTheRadioValue(t *testing.T) {
	merged := mergedFromAPIOnly(loadTeamtailorForm(t))
	f := mergedField(t, merged, "candidate[answers_attributes][0][boolean]")
	// The bank key for this question is its label; see matchBankAnswerKey.
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the yes/no question has no bank key, so a candidate could never answer it")
	}
	got, _, ok := resolveOne(f, map[string]string{key: "Yes"}, false, Facts{})
	if !ok || got.Value != "true" {
		t.Errorf("resolveOne(Yes) = %+v, %v; want the radio value %q", got, ok, "true")
	}
	if _, _, ok := resolveOne(f, map[string]string{key: "maybe"}, false, Facts{}); ok {
		t.Error("an answer matching neither offered alternative was accepted")
	}
}

// The agent is handed submit VALUES, not the text a candidate reads: a yes/no radio submits
// "true" and a choice submits a numeric id. Told to pick "2" it could not find the option, or
// worse pick one by position — so the task must name the label each value stands for.
func TestTeamtailorTaskNamesTheOptionBehindEachValue(t *testing.T) {
	merged := mergedFromAPIOnly(loadTeamtailorForm(t))
	yesno := mergedField(t, merged, "candidate[answers_attributes][0][boolean]")
	years := mergedField(t, merged, "candidate[answers_attributes][5][choice]")
	yesKey, ok := matchBankAnswerKey(yesno)
	if !ok {
		t.Fatal("the yes/no question has no bank key")
	}
	yearsKey, ok := matchBankAnswerKey(years)
	if !ok {
		t.Fatal("the choice question has no bank key")
	}
	pick := years.Options[1]
	answers := map[string]string{
		"first_name": "Ada", "last_name": "Lovelace", "email": "ada@example.com", "phone": "+15550100",
		yesKey: "Yes", yearsKey: pick.Label,
	}
	plan := Resolve(merged, answers, false)

	task := buildTask(buildTaskInput{Plan: plan, Merged: merged, ApplyURL: "https://careers.example.com/jobs/123/applications/new"})

	for _, want := range []string{
		fmt.Sprintf("- %q (id %q): true (the option labelled %q)", yesno.Label, yesno.ID, "Yes"),
		fmt.Sprintf("- %q (id %q): %s (the option labelled %q)", years.Label, years.ID, pick.Value, pick.Label),
	} {
		if !strings.Contains(task, want) {
			t.Errorf("task lacks %q", want)
		}
	}
	// A text field's value is not an option and must not grow a label suffix.
	if strings.Contains(task, "ada@example.com (the option labelled") {
		t.Error("a plain text value was annotated as an option label")
	}
}
