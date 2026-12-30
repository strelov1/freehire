package atsapply

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// A multiword level must be read as a whole: "Upper Intermediate" is B2, not B1.
func TestResolve_EnglishLevelReadsMultiwordLevelsWhole(t *testing.T) {
	opts := []applyform.Option{{Label: "Beginner", Value: "0"}, {Label: "Upper Intermediate", Value: "2"}, {Label: "Advanced", Value: "4"}}
	for level, want := range map[string]string{"B1": "", "B2": "2", "C1": "4"} {
		plan := Resolve([]MergedField{{ID: "q", Label: "What is your English level?", Kind: "select", Required: true, Options: opts}}, map[string]string{"english_level": level}, false)
		got := ""
		if len(plan.Fields) == 1 {
			got = plan.Fields[0].Value
		}
		if got != want {
			t.Errorf("level %s: got %q, want %q (a B1 candidate has no option of their rank and must park)", level, got, want)
		}
	}
}

// The drafting path must not undo a park resolveStandard made: an English-level question
// with no CV level, or a hear-about question with no fitting option, is never drafted.
func TestResolveWithDrafting_NeverDraftsAnEnglishLevelOrAHearAboutAnswer(t *testing.T) {
	fields := []MergedField{
		{ID: "q1", Label: "What is your level of proficiency in English?", Kind: "select", Required: true,
			Options: []applyform.Option{{Label: "Beginner", Value: "0"}, {Label: "Advanced", Value: "4"}}},
		{ID: "q2", Label: "How did you hear about us?", Kind: "text", Required: true},
		{ID: "q3", Label: "How did you hear about us?", Kind: "select", Required: true,
			Options: []applyform.Option{{Label: "Instagram", Value: "0"}, {Label: "TikTok", Value: "1"}}},
	}
	// q2 is answered deterministically; q1 and q3 have nothing and must stay parked.
	drafter := &fakeDrafter{answer: "Advanced", ok: true}
	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Fields) != 1 || plan.Fields[0].ID != "q2" || len(plan.Unmapped) != 2 || len(drafter.calls) != 0 {
		t.Errorf("plan = %+v, drafter calls = %v; want only q2 answered and the model never asked", plan, drafter.calls)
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

// A decline-picked option and a profile-derived yes/no are shown to the candidate before
// approval as they will be submitted, in the option's own words.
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
	if got["Are you a protected veteran?"] != "Decline to self-identify" || got["How did you hear about us?"] != "Job board" || got["Are you currently authorized to work in the U.S.?"] != "Yes" {
		t.Fatalf("preview fields = %+v, want the submit pass's deterministic answers shown", preview.Fields)
	}
	if len(preview.Pending) != 1 || preview.Pending[0].Label != "Are you a person of transgender experience?" {
		t.Fatalf("preview.Pending = %+v, want only the question with no decline option", preview.Pending)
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

// An optionless select is not free text: a parser can keep a select whose only option was an
// empty-valued placeholder, and the fixed "Job board" would be written where no offered
// option has that value. Only text and textarea take the fixed answer.
func TestResolve_HearAboutFixedAnswerIsForFreeTextOnly(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want bool
	}{{"text", true}, {"textarea", true}, {"select", false}} {
		f := MergedField{ID: "q", Label: "How did you hear about us?", Kind: tc.kind, Required: true}
		plan := Resolve([]MergedField{f}, map[string]string{}, false)
		if got := len(plan.Fields) == 1 && plan.Fields[0].Value == "Job board"; got != tc.want {
			t.Errorf("kind %s: plan = %+v, want answered=%v", tc.kind, plan.Fields, tc.want)
		}
	}
}
