package atsapply

import "testing"

func TestSalaryFigureRefusal(t *testing.T) {
	for _, tc := range []struct {
		id, label, answer string
		refused           bool
	}{
		// A preview stored before questions carried their id goes by its words.
		{"", "Expected yearly salary", "5000 USD/month", true},
		{"", "Expected yearly salary", "60000 USD/year", false},
		{"", "Expected yearly salary", "60000", false},
		{"desired_salary", "Expected annual pay for this role", "5000 USD/month", true},
		{"expected_salary", "Expected Salary", "120000", true},
		{"expected_salary", "Expected Salary", "120000 USD/year", false},
		{"", "How many years have you led a team?", "18 months", false},
		{"", "Would you relocate for a yearly salary of 90000?", "only if paid monthly", false},
		{"annual_salary", "annual_salary", "5000 USD/month", false},
	} {
		if got := SalaryFigureRefusal(tc.id, tc.label, tc.answer); (got != "") != tc.refused {
			t.Errorf("SalaryFigureRefusal(%q, %q, %q) = %q, want refused %v", tc.id, tc.label, tc.answer, got, tc.refused)
		}
	}
}
