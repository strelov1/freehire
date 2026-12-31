package classify

import (
	"slices"
	"strings"
	"testing"
)

// TestExecutiveGrades pins the C-suite, VP, director and head apart from each other, from the people who work for them and from the words that only look like them.
func TestExecutiveGrades(t *testing.T) {
	for want, titles := range map[string][]string{
		"c_level": {
			"CEO", "Group CFO - IT Product Company", "Co-Founder / CPO (remote)", "CPO / Co-Founder", "Co-Founder & CPO",
			"Founding CPO", "CTO / Principal Consultant", "CTO & Principal Consultant", "CEO and Principal Consultant", "CTO | Lead Consultant", "Deputy Chief Technology Officer",
			"Chief Risk & Compliance Officer", "Chief Diversity, Equity & Inclusion Officer", "Chief Nurse Executive",
			"Managing Director, Head of Trade Finance", "Senior Managing Director, Reinsurance", "Market President",
			"Chief of Staff / COO", "Chief of Staff & Chief Operating Officer",
			"Chief Financial Officer reporting to the Chief Executive Officer", "Chief Operating Officer, reporting to the Chief Executive Officer",
			"Chief People Officer and Assistant Chief Executive", "Chief of Staff and COO", "Chief Technology Officer (CTO) & Principal Consultant", "Global Head of Marketing / Chief Marketing Officer", "Chief Officer/CEO",
			"Director/a General", "Directora Financiera", "Генеральный директор", "Финансовый директор", "Directeur général",
			"Dyrektor Zarządzający", "CFO - Projets de transformation H/F",
			"Director-a General", "Director/as Financiero",
			// The board's Croatian title is not hidden by an English director beside it.
			"Izvršni direktor (m/ž) - Executive Director", "Financijski direktor / Finance Director (m/ž)",
			"Director of Operations\nGeneralni direktor",
		},
		"vp": {
			"VP, Operations", "Vice President - Engineering", "Senior Vice-President, Regulatory Affairs", "V.P. of Sales",
			"SVP, Treasury Management", "EVP - Commercial Contracts", "RVP, Enterprise Sales", "VP & Chief of Staff",
			"Assistant General Counsel - Vice President", "Chief Operating Office (COO) and Change Management - Vice President",
		},
		"director": {
			"Director of Engineering", "Senior Director, Product", "Associate Director, Tax", "Executive Director - Credit Risk",
			"Director, Head of Equity Derivatives", "Director, Communications (Office of the CEO)", "Medical Director",
			"Staff Care Program Director", "Director comercial", "Directora de Operaciones", "Директор по маркетингу",
			"Directeur des ressources humaines", "Directrice Marketing", "Vertriebsdirektor (m/w/d)", "Diretora de Operações",
			"Dyrektor Regionalny", "Direktor prodaje", "Regional Director - CEO's Office",
			"Internal Audit Director", "Directeur technique H/F",
			"Director-a Comercial", "Director, reporting directly to the CEO",
		},
		"head": {
			"Head of Engineering", "Global Head of Digital Assets", "Practice Head", "Sales Head (B2B)", "Head - Internal Audit",
			"Head, Supply Chain", "Head HR", "Руководитель проектного офиса", "Руководитель проектного управления", "Practice Head Data & Analytics", "Head of IT (reports to the CFO)",
			"Head of Used Cars & CPO", "Руководитель отдела продаж", "Leiter Rechnungswesen (m/w/d)",
			"Leitung Finanzen & Controlling", "IT-Leiter (m/w/d)", "Hoofd Inkoop",
		},
		"lead": {
			"Chief Engineer", "Survey Crew Chief", "Chief Accountant", "Chief Engineer reporting to the Chief Financial Officer", "Chief Accountant reporting to the Chief Financial Officer", "Editor-in-Chief", "Tech Lead (Path to CTO)",
			"Strategy & Operations Lead - Office of the CEO", "Руководитель группы разработки", "Teamleiter Vertrieb (m/w/d)",
			"Team-Leiterin Logistik", "Schicht-Leiter (m/w/d)", "Team Leiter Logistik", "Schicht Leiter", "Projekt Leiter", "Leitung Team Backoffice",
		},
		"senior": {
			"Senior Executive Assistant to the CEO", "Senior Associate, Trade Operations, Group COO",
			"Senior Associate, Regulatory Reporting (Form PF / CPO-PQR)",
			"CFO | Senior Analyst", "CFO & Treasury Senior Analyst", "Senior Art-Director", "Senior Art Director", "Senior Accountant (reporting into the CFO)", "Senior Accountant working for the CFO",
		},
		"principal": {"Principal Applied Scientist - CTO Office"},
		"junior":    {"Junior Creative Director", "Junior Account Director"},
		"intern": {
			"Marketing Director Intern", "Trainee Director", "Chief of Staff Intern", "Internship: Assistant to the Managing Director",
			"Intern - Chief Investment Officer - Front Office",
		},
		"": {
			"COO | Analyst", "CFO & Treasury Analyst", "COO & Control Management Associate", "CIO & CISO Business Analyst",
			"CFO | Finance Transformation Consultant", "Regional Head Chef", "Group Head Chef", "Area Head Coach", "Unit Head Nurse",
			"Accountant - Group Head Office", "Head IT Technician", "Head Sales Assistant",
			// Whoever works for an executive, and the rung below one.
			"Executive Assistant to the CEO", "EA to VP/Director", "CEO Assistant", "Secretary to the Managing Director",
			"Personal Assistant to Head HR", "Executive Assistant to the Practice Head", "Practice Head Assistant",
			"Assistant Head - Payroll",
			"Office Manager reporting directly to Director", "Accountant reporting direct to Finance Director",
			"Business Manager to the CEO", "Chief of Staff", "Chief of Staff, CFO", "Chief of Staff to the Chief Executive Officer", "Chief of Staff to the Chief Technology Officer", "Driver to the Chairman and CEO",
			"Assistant Director of Admissions", "Assistant Vice President - Operations", "AVP - Credit Risk",
			"Asistente del Director General", "Secretária do Diretor", "Помощник генерального директора",
			"Assistante du Directeur Général", "Assistante du Directeur/Directrice", "Asystentka Dyrektora Finansowego",
			// The office, the advice sold to it and its staff.
			"Operations Analyst - CEO's Office", "CTO Advisory Manager", "Analyst, Trade Operations, Group COO",
			"Consultant CFO Transformation", "Analyst / Associate - Office of the COO", "CFO Risk & Controls Analyst", "COO Risk and Controls Analyst", "Researcher - United States ENG/CPO/AISWP", "Field CTO",
			"Chief Data & Analytics Office - Associate", "Treasury and Chief Investment Office (TCIO) Controller, Analyst",
			// Another meaning of the word.
			"Head Chef", "Head Start Teacher", "Head & Neck Surgeon", "Art Director", "Art-Director", "Directeur artistique", "Directrice artistique", "Funeral Director",
			"Director of Photography", "Technicien CFO / CFA", "Chef.fe de Projet CFO Infrastructures H/F",
			"Responsable d'Activité CFO H/F", "Responsable Technique CFO H/F", "Psychologue 2nd degré Y0012 CIO PAMIERS100%", "CPO Sales Manager", "CPO & Parts Manager", "Company Secretary",
			// Whoever runs one shop, site, project or choir.
			"Store Director", "Directeur de magasin H/F", "Director de tienda", "Diretor de obra", "Директор магазина",
			"Руководитель проектов", "Музыкальный руководитель", "General Manager",
			"Direktorica poslovnice", "Direktor / Direktorica poslovnice",
		},
	} {
		for _, title := range titles {
			if got := Parse(title).Seniority; got != want {
				t.Errorf("Parse(%q).Seniority = %q, want %q", title, got, want)
			}
		}
	}
}

// TestExecutiveGradeOfACV pins the reading of a text longer than a title: a line hides only its own executives, and the highest grade wins, whatever language states it.
func TestExecutiveGradeOfACV(t *testing.T) {
	for want, cv := range map[string]string{
		"c_level":  "Director of Operations, 2015-2019\nDirecteur général, 2019-2025",
		"director": "Regional leader in retail banking\nReporting to the CEO and the CFO\nDirector of Operations, 2019-2025\nBranch Manager, 2012-2019",
		"head":     "Руководитель группы разработки, 2015-2019\nРуководитель отдела разработки, 2019-2025",
		"junior":   "Junior Account Director, 2024-2025\nBarista, 2023",
	} {
		if got := Parse(cv).Seniority; got != want {
			t.Errorf("Parse(%q).Seniority = %q, want %q", cv, got, want)
		}
	}
}

// An internship on one line of a CV and a directorship on another are two jobs.
func TestEntryGradeElsewhereInACVKeepsTheDirector(t *testing.T) {
	for _, cv := range []string{
		"Junior Engineer, 2012\nSenior Engineer, 2015\nDirector of Operations, 2019-2025",
		"Intern, 2010\nDirector of Engineering, 2019-2025",
		"Junior Account Director, 2015\nDirector of Sales, 2019-2025",
	} {
		if got := Parse(cv).Seniority; got != "director" {
			t.Errorf("Parse(%q).Seniority = %q, want director", cv, got)
		}
	}
}

// Between two entry directorships the table's precedence decides, whichever the CV lists first.
func TestEntryDirectorshipsReadTheSameInEitherOrder(t *testing.T) {
	for _, cv := range []string{
		"Junior Account Director, 2024\nTrainee Director, 2023",
		"Trainee Director, 2023\nJunior Account Director, 2024",
	} {
		if got := Parse(cv).Seniority; got != "junior" {
			t.Errorf("Parse(%q).Seniority = %q, want junior", cv, got)
		}
	}
}

// TestExecutiveAliases holds every executive row of the table to the two rules a new row would break silently: the gate lets it through, and an assistant to it does not take its grade.
func TestExecutiveAliases(t *testing.T) {
	for _, e := range seniorityTable {
		if !slices.Contains(executiveGrades, e.canonical) && e.alias != "chief" {
			continue
		}
		if !mentionsExecutive(e.alias) {
			t.Errorf("executiveStems do not open %q", e.alias)
		}
		if title := "Personal Assistant to the " + strings.ToUpper(e.alias); Parse(title).Seniority != "" {
			t.Errorf("Parse(%q).Seniority = %q, want none", title, Parse(title).Seniority)
		}
	}
}
