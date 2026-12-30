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
