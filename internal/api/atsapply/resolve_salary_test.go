package atsapply

import "testing"

// A salary figure stated for one pay period never answers a question asking for another.
// Measured on production 2026-11-28: n8n's "What is your expected yearly salary for the
// role?" took the profile's "5000 USD/month" over the banked "60000 USD per year" given to
// that very question, so the employer would have read 5000 a year.
func TestResolve_AnswersASalaryQuestionOnlyWithAFigureForItsPayPeriod(t *testing.T) {
	yearly := MergedField{ID: "q1", Label: "What is your expected yearly salary for the role?", Kind: "text", Required: true}

	t.Run("the banked yearly figure wins over a monthly profile one", func(t *testing.T) {
		answers := map[string]string{"desired_salary": "5000 USD/month", "topic:salary_expectation": "60000 USD per year"}

		plan := Resolve([]MergedField{yearly}, answers, false)

		if len(plan.Fields) != 1 || plan.Fields[0].Value != "60000 USD per year" {
			t.Fatalf("plan.Fields = %+v, want the yearly figure", plan.Fields)
		}
	})
	t.Run("no figure for that period parks", func(t *testing.T) {
		answers := map[string]string{"desired_salary": "5000 USD/month"}

		plan := Resolve([]MergedField{yearly}, answers, false)

		if len(plan.Fields) != 0 || len(plan.Unmapped) != 1 {
			t.Fatalf("plan = %+v, want the yearly question unanswered rather than given a monthly figure", plan)
		}
	})
	t.Run("a figure naming no period still answers", func(t *testing.T) {
		answers := map[string]string{"desired_salary": "60000 USD"}

		plan := Resolve([]MergedField{yearly}, answers, false)

		if len(plan.Fields) != 1 || plan.Fields[0].Value != "60000 USD" {
			t.Fatalf("plan.Fields = %+v, want the stated figure", plan.Fields)
		}
	})
	for _, figure := range []string{"500 USD/day", "2000 USD per week"} {
		t.Run(figure+" does not answer a yearly question", func(t *testing.T) {
			plan := Resolve([]MergedField{yearly}, map[string]string{"desired_salary": figure}, false)

			if len(plan.Fields) != 0 {
				t.Fatalf("plan.Fields = %+v, want %q kept off a yearly question", plan.Fields, figure)
			}
		})
	}
	t.Run("a label naming two periods still filters", func(t *testing.T) {
		annualForAWeek := MergedField{ID: "q2", Label: "Expected annual salary for a 40-hour work week?", Kind: "text", Required: true}
		answers := map[string]string{"desired_salary": "5000 USD/month", "topic:salary_expectation": "60000 USD per year"}

		plan := Resolve([]MergedField{annualForAWeek}, answers, false)

		if len(plan.Fields) != 1 || plan.Fields[0].Value != "60000 USD per year" {
			t.Fatalf("plan.Fields = %+v, want the yearly figure", plan.Fields)
		}
	})
	t.Run("a question no salary rule reaches still filters", func(t *testing.T) {
		requirements := MergedField{ID: "q3", Label: "What are your annual salary requirements?", Kind: "text", Required: true}
		key, ok := matchBankAnswerKey(requirements)
		if !ok {
			t.Fatal("want the question banked")
		}

		plan := Resolve([]MergedField{requirements}, map[string]string{key: "5000 USD/month"}, false)

		if len(plan.Fields) != 0 {
			t.Fatalf("plan.Fields = %+v, want a monthly figure kept off an annual question", plan.Fields)
		}
	})
}
