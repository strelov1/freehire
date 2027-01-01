package atsapply

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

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
		{"coming into the office", "Are you willing to come into the office?", map[string]string{"work_modes": "remote"}, "0"},
		{"an acknowledged hybrid role", "This is a hybrid role. Do you acknowledge and accept this?", map[string]string{"work_modes": "remote"}, "0"},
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
		{"office software is no place", "Are you proficient in Microsoft Office?", map[string]string{"work_modes": "remote"}, nil},
		{"an officer is no office", "Do you have a relationship with any employee, officer or director?", map[string]string{"work_modes": "remote"}, nil},
		{"past work is not a wish", "Do you have experience working in an office environment?", map[string]string{"work_modes": "remote"}, nil},
		{"a kind of cloud is no work mode", "Have you run hybrid cloud systems?", map[string]string{"work_modes": "remote"}, nil},
		{"office hours are no office", "Are you available during office hours?", map[string]string{"work_modes": "remote"}, nil},
		{"have they ever", "Have you ever worked in a hybrid environment?", map[string]string{"work_modes": "remote"}, nil},
		{"hybrid apps", "Have you built hybrid mobile apps?", map[string]string{"work_modes": "remote"}, nil},
		{"a program called Office", "Can you use Office products (Word, Excel)?", map[string]string{"work_modes": "remote"}, nil},
		{"knowing how", "Do you know how to use Word, Excel and Office?", map[string]string{"work_modes": "remote"}, nil},
		{"on-site work they did", "Have you worked on-site at a customer?", map[string]string{"work_modes": "remote"}, nil},
		{"in-person work they did", "Have you led in-person workshops?", map[string]string{"work_modes": "remote"}, nil},
		{"a yes would mean trouble", "Would you have any issue working on-site?", map[string]string{"work_modes": "onsite"}, nil},
		{"a yes would ask for help", "Would you need any accommodation to work on-site?", map[string]string{"work_modes": "onsite"}, nil},
		{"a skill, not a wish", "Can you build hybrid mobile apps?", map[string]string{"work_modes": "remote"}, nil},
		{"the office suite in a list", "Are you comfortable using Word, Excel and Office?", map[string]string{"work_modes": "remote"}, nil},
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
		"Are you legally allowed to work in the United States?",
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

// Willingness to move is not a NEED for relocation assistance: "Do you require relocation
// assistance?" answered Yes claims the candidate is asking the employer to fund a move.
func TestResolve_RelocationAssistanceIsNotWillingness(t *testing.T) {
	f := MergedField{ID: "q", Label: "Do you require relocation assistance?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Yes", Value: "yes"}, {Label: "No", Value: "no"}}}
	answers := map[string]string{"willing_to_relocate": "yes"}
	if plan := Resolve([]MergedField{f}, answers, false); plan.FullyResolved() {
		t.Errorf("answered relocation assistance from willingness: %+v", plan.Fields)
	}
	// The plain willingness question stays answerable.
	plain := MergedField{ID: "q", Label: "Are you willing to relocate?", Kind: "select", Required: true, Options: f.Options}
	if plan := Resolve([]MergedField{plain}, answers, false); len(plan.Fields) != 1 || plan.Fields[0].Value != "yes" {
		t.Errorf("plain relocation question: plan = %+v, want yes", plan.Fields)
	}
}

// A compound ask across two standard categories — work mode AND work authorization. The
// mode resolver would answer Yes from work_modes alone, and the conflicting authorization
// fact would never be consulted. No single resolver establishes the whole answer: it parks.
func TestResolve_CompoundQuestionAcrossCategoriesParks(t *testing.T) {
	f := MergedField{ID: "q", Label: "Are you willing to work on-site and legally authorized to work in this country?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Yes", Value: "yes"}, {Label: "No", Value: "no"}}}
	answers := map[string]string{"work_modes": "onsite", "authorized_countries": "BR"}
	plan := Resolve([]MergedField{f}, answers, false, Facts{JobCountries: []string{"us"}})
	if plan.FullyResolved() {
		t.Errorf("compound ask answered from the mode alone: %+v", plan.Fields)
	}
}
