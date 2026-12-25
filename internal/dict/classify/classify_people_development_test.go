package classify

import (
	"slices"
	"testing"
)

// TestPeopleDevelopmentTitles pins the change, transformation, L&D and organisational
// development titles in English and Danish.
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
		{"L&D Partner", "learning_development", ""},
		{"Learning Partner", "learning_development", ""},
		{"Learning & Development Specialist", "learning_development", ""},
		{"Leadership Development Manager", "learning_development", ""},
		{"Talent Development Partner", "learning_development", ""},
		{"Organizational Development Consultant", "hr", ""},
		{"Organisational Effectiveness Partner", "hr", ""},
		{"OD Consultant", "hr", ""},
		{"Corporate Trainer", "learning_development", ""},
		{"Workshop Facilitator", "hr", ""},
		{"Læringskonsulent til HR", "learning_development", ""},
		{"L&D-partner til Novo Nordisk", "learning_development", ""},
		{"Konsulent med fokus på lederudvikling", "learning_development", ""},
		{"Lederudvikler", "learning_development", ""},
		{"Senior OD-konsulent til Region Hovedstaden", "hr", "senior"},
		{"Chefkonsulent, organisationsudvikling", "hr", ""},

		// Learning specializations.
		{"Instructional Designer", "instructional_design", ""},
		{"Learning Experience Designer", "instructional_design", ""},
		{"Head of Learning Design", "instructional_design", "c_level"},
		{"LMS Administrator", "digital_learning", ""},
		{"Digital Learning Designer", "digital_learning", ""},
		{"E-Learning Designer", "digital_learning", ""},
		{"Asst Dir Learning Strategy", "learning_strategy", ""},
		{"Learning Operations Specialist", "learning_strategy", ""},
		{"Sr. Tech Learning Programs Specialist", "learning_strategy", "senior"},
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
		{"L&D Technician", ""}, // labor and delivery
		{"RN - L&D", "healthcare"},
		{"L&D Manager", ""},
		{"Head of Learning Support", "education"},
		{"Machine Learning Operations Engineer", "ml_ai"},
		{"Technical Writer", "technical_writing"},
		{"Technical Writer - Learning and Development", "technical_writing"},
		{"HR Business Partner", "hr"},                                  // the nurse on the labor and delivery unit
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

// TestPeopleDevelopmentTitlesByLanguage pins the same roles in German, Dutch, French,
// Spanish, Portuguese and Polish, each read by its own fallback table, beside the titles
// that share a word and are another job.
func TestPeopleDevelopmentTitlesByLanguage(t *testing.T) {
	cases := []struct {
		title, category string
	}{
		// German.
		{"Change-Manager (m/w/d)", "project_management"},
		{"Referent Veränderungsmanagement (m/w/d)", "project_management"},
		{"Transformationsmanager (m/w/d)", "project_management"},
		{"Personalentwickler (m/w/d)", "learning_development"},
		{"Referent Personalentwicklung (m/w/d)", "learning_development"},
		{"Organisationsentwicklerin (m/w/d)", "hr"},
		{"Referent Führungskräfteentwicklung (m/w/d)", "learning_development"},
		{"Inhouse-Trainer (m/w/d)", "learning_development"},
		{"IT-Change-Manager (m/w/d)", "devops"},                            // the ITIL change desk
		{"Konstrukteur Änderungsmanagement (m/w/d)", "engineering_design"}, // engineering change
		{"Trainer (m/w/d)", ""},                                            // the sports coach as often
		{"Fitnesstrainer (m/w/d)", ""},                                     //
		{"IT Change-Manager (m/w/d)", "devops"},
		{"Foreign-Exchange-Manager (m/w/d)", ""},

		// Dutch.
		{"Verandermanager", "project_management"},
		{"Adviseur verandermanagement", "project_management"},
		{"Organisatieontwikkelaar", "hr"},
		{"Adviseur organisatieontwikkeling", "hr"},
		{"Adviseur leiderschapsontwikkeling", "hr"},
		{"L&D-adviseur", "learning_development"},
		{"Opleidingsadviseur", "learning_development"},
		{"Bedrijfstrainer", "learning_development"},
		{"Trainer/coach", ""},
		{"Transitiemanager", ""}, // the energy transition as often

		// French.
		{"Consultant en conduite du changement H/F", "project_management"},
		{"Chargé de gestion du changement", "project_management"},
		{"Chargé de développement organisationnel", "hr"}, // not the business developer
		{"Responsable formation H/F", "learning_development"},
		{"Chargée de formation H/F", "learning_development"},
		{"Formateur interne H/F", "learning_development"},
		{"Ingénieur pédagogique H/F", "instructional_design"},
		{"Formateur", "education"},
		{"Gestionnaire des changements ITIL", ""},
		{"Consultant ITIL en gestion du changement", "devops"},
		{"Chargé de mission changement climatique", "occupational_safety"},
		{"Facilitateur", ""},

		// Spanish.
		{"Consultor de gestión del cambio", "project_management"},
		{"Técnico de desarrollo organizacional", "hr"},
		{"Responsable de formación", "learning_development"},
		{"Formador interno", "learning_development"},
		{"Técnico de formación", "learning_development"},
		{"Formador", "education"},
		{"Técnico de gestión de cambios ITIL", ""},
		{"Consultor de gestión del cambio ITIL", "devops"},
		{"Técnico de gestión del cambio climático", "occupational_safety"},
		{"Facilitador", ""},

		// Portuguese.
		{"Consultor de gestão da mudança", "project_management"},
		{"Gestor de mudança organizacional", "project_management"},
		{"Especialista em desenvolvimento organizacional", "hr"},
		{"Analista de treinamento e desenvolvimento", "learning_development"},
		{"Analista de gestão de mudanças ITIL", ""},
		{"Analista de gestão da mudança climática", "occupational_safety"},

		// Polish.
		{"Specjalista ds. zarządzania zmianą", "project_management"},
		{"Specjalista ds. rozwoju organizacji", "hr"},
		{"Specjalista ds. szkoleń i rozwoju", "learning_development"},
		{"Specjalista ds. szkoleń i rozwoju pracowników", "learning_development"},
		{"Trener wewnętrzny", "learning_development"},
		{"Trener biznesu (k/m)", "learning_development"},
		{"Specjalista ds. zarządzania zmianami IT", ""}, // the ITIL desk manages "zmianami"
		{"Trener personalny", "personal_services"},
		{"Trener piłki nożnej", ""},
		{"Dyrektor ds. rozwoju biznesu", "sales"},
		{"Kierowca - szkolenie zapewniamy", "logistics"},
		{"Aplikacja spontaniczna — specjalista ds. szkoleń", ""}, // not a posting
	}
	for _, c := range cases {
		if got := Parse(c.title).Category; got != c.category {
			t.Errorf("Parse(%q).Category = %q, want %q", c.title, got, c.category)
		}
	}
}

func TestLearningCategories(t *testing.T) {
	for title, category := range map[string]string{
		"Machine Learning Strategist":          "ml_ai",
		"Deep Learning Strategist":             "ml_ai",
		"Learning Strategist":                  "learning_strategy",
		"Digital Learning Designer":            "digital_learning",
		"E-Learning Designer":                  "digital_learning",
		"Learning Designer":                    "instructional_design",
		"Machine Learning Operations Engineer": "ml_ai",
		"Machine Learning Design":              "ml_ai",
		"Deep Learning Strategy":               "ml_ai",
	} {
		if got := Categories(title); !slices.Equal(got, []string{category}) {
			t.Errorf("Categories(%q) = %v, want [%s]", title, got, category)
		}
	}
}
