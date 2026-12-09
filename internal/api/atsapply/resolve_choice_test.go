package atsapply

import (
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// The same priority on a field with options: a typed figure that fits no option parks the
// question rather than letting a different banked figure answer it.
func TestResolve_ATypedFactOutranksABankedAnswerOnASelect(t *testing.T) {
	f := MergedField{ID: "question_1", Label: "What is your desired salary?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "80000", Value: "1"}, {Label: "100000", Value: "2"}}}
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the salary question has no bank key")
	}
	answers := map[string]string{"desired_salary": "120000 USD per year", key: "80000"}

	if got, _, ok := resolveOne(f, answers, false, Facts{}); ok {
		t.Fatalf("resolved to %+v, want a park: the banked figure contradicts the typed one", got)
	}
}

// A choice question that is ABOUT a contact fact ("Do you have a preferred first name?") does
// not take the fact as its answer; the candidate's own answer to it does.
func TestResolve_AYesNoAboutAContactFactIsAnsweredFromTheBank(t *testing.T) {
	f := MergedField{ID: "question_2", Label: "Do you have a preferred first name?", Kind: "radio", Required: true,
		Options: []applyform.Option{{Label: "Yes", Value: "true"}, {Label: "No", Value: "false"}}}
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the question has no bank key")
	}
	answers := map[string]string{"first_name": "Ada", key: "No"}

	got, _, ok := resolveOne(f, answers, false, Facts{})
	if !ok || got.Value != "false" {
		t.Fatalf("resolved to %+v, %v; want the banked No (false)", got, ok)
	}
}
