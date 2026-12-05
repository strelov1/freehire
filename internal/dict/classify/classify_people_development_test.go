package classify

import "testing"

// TestPeopleDevelopmentTitles pins the change, transformation, L&D and organisational
// development titles, in English and Danish. None of them resolved before: change and
// transformation file with the PMO (project_management, beside the agile coach), the
// people-development function with hr (beside "Learning and Development").
func TestPeopleDevelopmentTitles(t *testing.T) {
	cases := []struct {
		title, category, seniority string
	}{
		// Change and transformation.
		{"Change Manager", "project_management", ""},
		{"Organisational Change Manager - AI adoption", "project_management", ""},
		{"Change Management Specialist", "project_management", ""},
		{"Change Lead, Finance Systems", "project_management", "lead"},
		{"Transformation Manager", "project_management", ""},
		{"Digital Transformation Manager", "project_management", ""},
		{"Transformation Office Lead", "project_management", "lead"},
		{"Strategy Execution Manager", "project_management", ""},
		{"Agile Coach", "project_management", ""},
		{"Forandringsleder til digitalisering", "project_management", "lead"},
		{"Forandringskonsulent", "project_management", ""},

		// Learning and development, organisational development.
		{"L&D Partner", "hr", ""},
		{"Learning Partner", "hr", ""},
		{"Learning & Development Specialist", "hr", ""},
		{"Leadership Development Manager", "hr", ""},
		{"Talent Development Partner", "hr", ""},
		{"Organizational Development Consultant", "hr", ""},
		{"Organisational Effectiveness Partner", "hr", ""},
		{"OD Consultant", "hr", ""},
		{"Corporate Trainer", "hr", ""},
		{"Workshop Facilitator", "hr", ""},
		{"Læringskonsulent til HR", "hr", ""},
		{"L&D-partner til Novo Nordisk", "hr", ""},
		{"Konsulent med fokus på lederudvikling", "hr", ""},
		{"Lederudvikler", "hr", ""},
		{"Senior OD-konsulent til Region Hovedstaden", "hr", "senior"},
		{"Chefkonsulent, organisationsudvikling", "hr", ""},

		// Instructional and learning design stay the authoring craft.
		{"Instructional Designer", "technical_writing", ""},
		{"Learning Experience Designer", "technical_writing", ""},
	}
	for _, c := range cases {
		got := Parse(c.title)
		if got.Category != c.category || got.Seniority != c.seniority {
			t.Errorf("Parse(%q) = {%q, %q}, want {%q, %q}", c.title, got.Category, got.Seniority, c.category, c.seniority)
		}
	}
}

// TestPeopleDevelopmentTitlesDoNotOverreach pins the titles that share a word with the
// vocabulary above and are another job.
func TestPeopleDevelopmentTitlesDoNotOverreach(t *testing.T) {
	cases := []struct {
		title, category string
	}{
		{"IT Change Manager", "devops"},          // the ITIL change desk
		{"Release and Change Manager", "devops"}, // filed with the release manager
		{"Change Manager (ITIL)", "devops"},
		{"Change Manager - ITIL", "devops"},
		{"IT Change Management Lead", "devops"},
		{"L&D Technician", ""},                                         // labor and delivery
		{"RN - L&D", "healthcare"},                                     // the nurse on the labor and delivery unit
		{"Engineering Change Coordinator", "industrial_engineering"},   // a PLM change order
		{"Climate Change Manager", "occupational_safety"},              // the sustainability seat
		{"Data Transformation Engineer", "data_engineering"},           // a data pipeline
		{"Leadership Development Program - Supply Chain", "logistics"}, // a rotation in the function
		{"Operations Leadership Development Program", ""},              // the same, naming no craft
		{"OD Grinder Operator", ""},                                    // outside diameter
		{"Facilitator", ""},                                            // care and community groups as often
		{"Program Facilitator", ""},                                    //
		{"Exchange Lead", ""},                                          // "change" inside a word
		{"Træner", ""},                                                 // mostly the sports coach
		{"Fodboldtræner", ""},                                          //
		{"Proceskonsulent", ""},                                        // production process as often as facilitation
	}
	for _, c := range cases {
		if got := Parse(c.title).Category; got != c.category {
			t.Errorf("Parse(%q).Category = %q, want %q", c.title, got, c.category)
		}
	}
}
