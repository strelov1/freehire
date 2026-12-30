package atsapply

import "testing"

func phoneCountryQuestion() MergedField {
	return MergedField{ID: "country", Label: "Phone country code", Kind: "text", Required: true, Section: sectionPhoneCountry}
}

func TestResolvePhoneCountry(t *testing.T) {
	cases := []struct {
		name    string
		answers map[string]string
		want    string // empty: the question stays with the candidate
	}{
		{"dialling code", map[string]string{"phone": "+351 912 000 000"}, "Portugal"},
		{"dialling code wins over the location", map[string]string{"phone": "+44 7700 900000", "location": "Lisbon, Portugal"}, "United Kingdom"},
		{"shared code told apart by the location", map[string]string{"phone": "+1 416 555 0100", "location": "Toronto, Canada"}, "Canada"},
		{"shared code nothing tells apart", map[string]string{"phone": "+1 416 555 0100", "location": "Berlin, Germany"}, ""},
		{"domestic number completed by its trunk digit", map[string]string{"phone": "0501234567", "location": "Riyadh, Saudi Arabia"}, "Saudi Arabia"},
		// Where a person lives is not evidence of where their number is from
		// (normalizePhoneE164): a relocated candidate keeps a home-country number.
		{"domestic number only the location could place", map[string]string{"phone": "612 34 56 78", "location": "Madrid, Spain"}, ""},
		{"home number under a foreign location", map[string]string{"phone": "89161234567", "location": "Berlin, Germany"}, ""},
		{"no phone", map[string]string{"location": "Madrid, Spain"}, ""},
		{"no facts", map[string]string{}, ""},
		{"banked answer", map[string]string{"location": "Madrid, Spain", "topic:phone country code": "Portugal"}, "Portugal"},
		{"dialling code wins over a banked answer", map[string]string{"phone": "+34 612 345 678", "topic:phone country code": "Portugal"}, "Spain"},
		// Where they live, answered to another form's question, is not the number's country.
		{"a banked country of residence", map[string]string{"phone": "89161234567", "topic:country": "Germany"}, ""},
		// The picker's own spelling, where the English country name differs from it.
		{"north macedonia", map[string]string{"phone": "+389 70 123 456"}, "North Macedonia"},
		{"macao", map[string]string{"phone": "+853 6612 3456"}, "Macao SAR China"},
		// A number typed without a code is rewritten under the country they named, not the one
		// they live in.
		{"banked answer beats the location's code", map[string]string{"phone": "0612345678", "location": "Amsterdam, Netherlands", "topic:phone country code": "France"}, "France"},
		{"banked answer tells a shared code apart", map[string]string{"phone": "+1 416 555 0100", "location": "Berlin, Germany", "topic:phone country code": "Canada"}, "Canada"},
		{"unknown dialling code", map[string]string{"phone": "+999 12345678", "location": "Madrid, Spain"}, ""},
		// The phone field beside the picker is also answered from the bank.
		{"banked phone number", map[string]string{"topic:phone": "+351 912 000 000"}, "Portugal"},
		{"profile phone wins over a banked one", map[string]string{"phone": "+34 612 345 678", "topic:phone": "+351 912 000 000"}, "Spain"},
		// A saved country the number's own code rules out is not sent beside it; a number with
		// no code has nothing to rule it out with.
		{"banked answer the code rules out", map[string]string{"phone": "+1 416 555 0100", "location": "Berlin, Germany", "topic:phone country code": "Germany"}, ""},
		{"banked answer beside a number with no code", map[string]string{"phone": "612 34 56 78", "topic:phone country code": "Spain"}, "Spain"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := Resolve([]MergedField{phoneCountryQuestion()}, c.answers, false)
			var got string
			if len(plan.Fields) == 1 {
				got = plan.Fields[0].Value
			}
			if got != c.want {
				t.Errorf("country = %q, want %q (plan %+v)", got, c.want, plan)
			}
		})
	}
}

// A "Country" question that is not the phone's picker asks where the candidate lives, which
// a dialling code does not say.
func TestResolvePhoneCountry_LeavesAnotherCountryQuestionAlone(t *testing.T) {
	f := MergedField{ID: "country", Label: "Country", Kind: "text", Required: true}
	plan := Resolve([]MergedField{f}, map[string]string{"phone": "+351 912 000 000"}, false)
	if len(plan.Fields) != 0 {
		t.Errorf("plan = %+v, want the question left to the candidate", plan)
	}
}

// The number sent and the picker beside it must name the same country.
func TestTaskValue_WritesTheCodeOfTheCountryTheCandidateNamed(t *testing.T) {
	answers := map[string]string{"location": "Amsterdam, Netherlands", "topic:phone country code": "France"}
	got := taskValue(MergedField{ID: "phone"}, ResolvedField{ID: "phone", Value: "0612345678"}, answers)
	if got != "+33612345678" {
		t.Errorf("phone = %q, want +33612345678", got)
	}
}
