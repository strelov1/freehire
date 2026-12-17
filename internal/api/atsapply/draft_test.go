package atsapply

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

type fakeDrafter struct {
	answer string
	ok     bool
	err    error
	calls  []string // question ids Draft was called for
	facts  []string // the grounding claims of the last call
}

func (f *fakeDrafter) Draft(ctx context.Context, question MergedField, grounding GroundingContext) (string, bool, error) {
	f.calls = append(f.calls, question.ID)
	f.facts = f.facts[:0]
	for _, a := range grounding.Atoms {
		f.facts = append(f.facts, a.Claim)
	}
	return f.answer, f.ok, f.err
}

func TestResolveWithDrafting_DraftsAnOtherwiseUnmappedFreeTextField(t *testing.T) {
	// Not a "how did you hear" question: that one has a deterministic answer now (standard.go)
	// and never reaches the drafter.
	fields := []MergedField{{ID: "question_1", Label: "What interests you about this role?", Kind: "text", Required: true}}
	drafter := &fakeDrafter{answer: "The team's scale and its testing culture.", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "The team's scale and its testing culture." {
		t.Fatalf("plan.Fields = %+v, want the drafted answer", plan.Fields)
	}
	if len(plan.Unmapped) != 0 {
		t.Errorf("unmapped = %+v, want none", plan.Unmapped)
	}
	if len(drafter.calls) != 1 || drafter.calls[0] != "question_1" {
		t.Errorf("Draft calls = %v, want exactly one for question_1", drafter.calls)
	}
}

func TestResolveWithDrafting_NeverDraftsASensitiveField(t *testing.T) {
	fields := []MergedField{{ID: "question_2", Label: "What is your desired salary?", Kind: "text", Required: true}}
	drafter := &fakeDrafter{answer: "should never be used", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 {
		t.Fatalf("Draft calls = %v, want none — a sensitive field must never reach the drafter", drafter.calls)
	}
	if len(plan.Unmapped) != 1 || plan.Unmapped[0].ID != "question_2" {
		t.Fatalf("unmapped = %+v, want the sensitive field parked", plan.Unmapped)
	}
}

func TestResolveWithDrafting_UngroundableDraftStillParks(t *testing.T) {
	fields := []MergedField{{ID: "question_3", Label: "Describe a niche hobby", Kind: "text", Required: true}}
	drafter := &fakeDrafter{ok: false} // the drafter found no basis for an answer

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 0 {
		t.Errorf("plan.Fields = %+v, want nothing filled", plan.Fields)
	}
	if len(plan.Unmapped) != 1 || plan.Unmapped[0].ID != "question_3" {
		t.Fatalf("unmapped = %+v, want the ungroundable field parked", plan.Unmapped)
	}
}

// The "never guess past what the widget offers" rule applies to a drafted answer exactly
// as it does to a deterministic one.
func TestResolveWithDrafting_ADraftMatchingNoOfferedOptionStillParks(t *testing.T) {
	fields := []MergedField{{
		ID: "question_4", Label: "Are you willing to relocate?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Yes", Value: "1"}, {Label: "No", Value: "0"}},
	}}
	drafter := &fakeDrafter{answer: "Maybe, depends on the offer", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 0 {
		t.Errorf("plan.Fields = %+v, want nothing filled — the draft matches no offered option", plan.Fields)
	}
	if len(plan.Unmapped) != 1 {
		t.Fatalf("unmapped = %+v, want the field still parked", plan.Unmapped)
	}
}

func TestResolveWithDrafting_ADraftMatchingAnOfferedOptionUsesThePlatformValue(t *testing.T) {
	fields := []MergedField{{
		ID: "question_5", Label: "Which best describes your experience with Go?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Yes", Value: "1"}, {Label: "No", Value: "0"}},
	}}
	drafter := &fakeDrafter{answer: "Yes", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "1" {
		t.Fatalf("plan.Fields = %+v, want the option's platform value (1)", plan.Fields)
	}
}

func TestResolveWithDrafting_AnOptionalFieldIsNeverDrafted(t *testing.T) {
	fields := []MergedField{{ID: "question_6", Label: "Anything else?", Kind: "text", Required: false}}
	drafter := &fakeDrafter{answer: "should never be used", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 {
		t.Errorf("Draft calls = %v, want none for an optional field", drafter.calls)
	}
	if len(plan.Fields) != 0 || len(plan.Unmapped) != 0 {
		t.Errorf("plan = %+v, want the optional field left alone entirely", plan)
	}
}

func TestResolveWithDrafting_ADeterministicallyResolvedFieldIsNeverSentToTheDrafter(t *testing.T) {
	fields := []MergedField{{ID: "first_name", Kind: "text", Required: true}}
	drafter := &fakeDrafter{answer: "should never be used", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{"first_name": "Ada"}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 {
		t.Errorf("Draft calls = %v, want none — the field already resolved deterministically", drafter.calls)
	}
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "Ada" {
		t.Fatalf("plan.Fields = %+v, want the deterministic answer", plan.Fields)
	}
}

func TestResolveWithDrafting_ANilDrafterLeavesTheDeterministicPlanUnchanged(t *testing.T) {
	fields := []MergedField{{ID: "question_7", Label: "Anything else?", Kind: "text", Required: true}}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, nil, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Unmapped) != 1 {
		t.Fatalf("unmapped = %+v, want the field parked exactly as Resolve alone would", plan.Unmapped)
	}
}

func TestResolveWithDrafting_ADrafterErrorPropagates(t *testing.T) {
	fields := []MergedField{{ID: "question_8", Label: "Anything else?", Kind: "text", Required: true}}
	drafter := &fakeDrafter{err: errors.New("model unavailable")}

	if _, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0); err == nil {
		t.Fatal("want the drafter's error surfaced, not swallowed into a park")
	}
}

func TestResolveWithDrafting_NeverDraftsAGeographyField(t *testing.T) {
	fields := []MergedField{{ID: "question_9", Label: "Current State of Residence", Kind: "select", Required: true}}
	drafter := &fakeDrafter{answer: "should never be used", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 {
		t.Fatalf("Draft calls = %v, want none — a geography field must never reach the drafter", drafter.calls)
	}
	if len(plan.Unmapped) != 1 || plan.Unmapped[0].ID != "question_9" {
		t.Fatalf("unmapped = %+v, want the geography field parked", plan.Unmapped)
	}
}

func TestResolveWithDrafting_AGeographyFieldAlreadyMappedByIDIsStillFilled(t *testing.T) {
	// A geography-labeled field that already resolves deterministically (e.g. the
	// candidate's known "location" answer) is filled exactly as before this rule
	// existed — the park check only ever applies to what Resolve left unmapped.
	fields := []MergedField{{ID: "location", Label: "Current State of Residence", Kind: "text", Required: true}}
	drafter := &fakeDrafter{answer: "should never be used", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{"location": "Florianópolis, Brazil"}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 {
		t.Errorf("Draft calls = %v, want none — the field already resolved deterministically", drafter.calls)
	}
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "Florianópolis, Brazil" {
		t.Fatalf("plan.Fields = %+v, want the known location answer", plan.Fields)
	}
}

// Found by code review: isSensitiveLabel("") is unconditionally false (an empty string
// contains no keyword), so a DOM-only field the platform's schema never labeled — exactly
// the shape reconcile.go's own test cites an EEOC/demographic field as the canonical
// example of — passed draftable's sensitivity check by having nothing to check at all. A
// field with no label can never be VERIFIED non-sensitive, so it must never be drafted.
func TestResolveWithDrafting_AFieldWithNoLabelIsNeverDrafted(t *testing.T) {
	fields := []MergedField{{ID: "42736", Label: "", Kind: "text", Required: true}}
	drafter := &fakeDrafter{answer: "should never be used", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), fields, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 {
		t.Fatalf("Draft calls = %v, want none — an unlabeled field cannot be verified non-sensitive", drafter.calls)
	}
	if len(plan.Unmapped) != 1 || plan.Unmapped[0].ID != "42736" {
		t.Fatalf("unmapped = %+v, want the unlabeled field parked", plan.Unmapped)
	}
}

// A person answers a choice in their own words ("about 3 years"), which never equals an
// option label; the banked words are mapped onto an option — even on a checkbox group, which
// is never drafted from the experience bank.
func TestResolveWithDrafting_MapsABankedAnswerOntoAnOfferedOption(t *testing.T) {
	f := MergedField{
		ID: "pm_years", Label: "How many years of experience do you have in product management?", Kind: "checkbox_group", Multi: true, Required: true,
		Options: []applyform.Option{{Label: "Less than 2 years", Value: "a"}, {Label: "2 to 4 years", Value: "b"}},
	}
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("question has no bank key")
	}
	drafter := &fakeDrafter{answer: "2 to 4 years", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), []MergedField{f}, map[string]string{key: "about 3 years"}, drafter,
		GroundingContext{Atoms: []experience.Atom{{Claim: "Led a team"}}}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "b" || len(plan.Unmapped) != 0 {
		t.Fatalf("plan = %+v, want the 2-to-4 option resolved", plan)
	}
	if len(drafter.facts) != 1 || !strings.Contains(drafter.facts[0], "about 3 years") {
		t.Fatalf("grounding = %q, want only the banked answer", drafter.facts)
	}

	preview := PreviewAnswers([]MergedField{f}, map[string]string{key: "about 3 years"}, false)
	if len(preview.Pending) != 1 || !preview.Pending[0].WillDraftAtSubmission {
		t.Fatalf("preview.Pending = %+v, want it marked as answered at submission", preview.Pending)
	}
}

// A banked answer no option fits parks the question rather than drafting a different one.
func TestResolveWithDrafting_ABankedAnswerNoOptionFitsParks(t *testing.T) {
	f := MergedField{
		ID: "pm_years", Label: "How many years of experience do you have in product management?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Less than 2 years", Value: "a"}, {Label: "2 to 4 years", Value: "b"}},
	}
	key, _ := matchBankAnswerKey(f)
	drafter := &fakeDrafter{answer: "", ok: false}

	plan, err := ResolveWithDrafting(context.Background(), []MergedField{f}, map[string]string{key: "it depends"}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 0 || len(plan.Unmapped) != 1 || len(drafter.calls) != 1 {
		t.Fatalf("plan = %+v, calls = %v; want one mapping attempt and the field parked", plan, drafter.calls)
	}
}

// The sensitive gate wins over a banked answer too: only a verbatim option fills it.
func TestResolveWithDrafting_NeverMapsABankedAnswerToASensitiveChoice(t *testing.T) {
	f := MergedField{
		ID: "gender", Label: "What is your gender?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Male", Value: "m"}, {Label: "Female", Value: "f"}},
	}
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("question has no bank key")
	}
	drafter := &fakeDrafter{answer: "Male", ok: true}
	plan, err := ResolveWithDrafting(context.Background(), []MergedField{f}, map[string]string{key: "I am a man"}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 || len(plan.Unmapped) != 1 {
		t.Fatalf("calls = %v, plan = %+v; want no model call and the field parked", drafter.calls, plan)
	}
}

// A DOM-only field with options but no label cannot be verified non-sensitive: fail closed.
func TestResolveWithDrafting_NeverMapsABankedAnswerToAnUnlabeledChoice(t *testing.T) {
	f := MergedField{
		ID: "gender", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Male", Value: "m"}, {Label: "Female", Value: "f"}},
	}
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("question has no bank key")
	}
	drafter := &fakeDrafter{answer: "Male", ok: true}
	plan, err := ResolveWithDrafting(context.Background(), []MergedField{f}, map[string]string{key: "I am a man"}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(drafter.calls) != 0 || len(plan.Unmapped) != 1 {
		t.Fatalf("calls = %v, plan = %+v; want no model call and the field parked", drafter.calls, plan)
	}
}

// A number input is a short free-text answer like any text input: mapping applyform's number
// type onto its own Kind must not silently make a required numeric question undraftable.
// A select with no captured options (Manatal's languages, nationalities and industries) takes
// any text, so a drafted answer would reach the form unchecked against what it offers: it
// parks. The candidate's own answer for it still fills it.
func TestResolveWithDrafting_NeverDraftsASelectWithNoOptions(t *testing.T) {
	field := MergedField{ID: "languages", Label: "Languages you speak", Kind: "select", Multi: true, Required: true}
	drafter := &fakeDrafter{answer: "English", ok: true}

	plan, err := ResolveWithDrafting(context.Background(), []MergedField{field}, map[string]string{}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 0 || len(drafter.calls) != 0 {
		t.Fatalf("plan.Fields = %+v after drafter calls %v; want it parked with no draft", plan.Fields, drafter.calls)
	}

	topic, _ := bankTopicKeyForTest(t, questionText(field))
	plan, err = ResolveWithDrafting(context.Background(), []MergedField{field}, map[string]string{topic: "English, Polish"}, drafter, GroundingContext{}, false, nil, 0, 0)
	if err != nil {
		t.Fatalf("ResolveWithDrafting: %v", err)
	}
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "English, Polish" {
		t.Fatalf("plan.Fields = %+v, want the candidate's own answer", plan.Fields)
	}
}

func TestDraftable_ANumberFieldIsDraftableLikeText(t *testing.T) {
	if !draftable(MergedField{ID: "q", Label: "How many years of Go experience do you have?", Kind: "number", Required: true}) {
		t.Error("a required number question should be draftable, the same as a text one")
	}
}
