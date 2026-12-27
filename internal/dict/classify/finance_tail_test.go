package classify

import (
	"slices"
	"testing"
)

// TestParse_FinancialServices pins the split of the banking, insurance, payments and investment
// work out of finance, which keeps every company's own books.
func TestParse_FinancialServices(t *testing.T) {
	cases := []struct{ title, want string }{
		// Banking and lending.
		{"Head of Digital Banking & Self-Service", "financial_services"},
		{"Private Client Banker - Mount Holly Branch", "financial_services"},
		{"Senior Credit Analyst", "financial_services"},
		{"VP Financial Institutions & Business Trade", "financial_services"},
		{"Head of Structured Finance", "financial_services"},
		{"Trade Finance Officer - Document Checking", "financial_services"},
		{"Мобильный банкир", "financial_services"},
		{"Ejecutivo Banca Pyme", "financial_services"},

		// Payments and cards.
		{"Head of ATMs & Payments", "financial_services"},
		{"Payment Operations Lead", "financial_services"},
		{"Lead Acquiring", "financial_services"},

		// Insurance.
		{"Senior Pricing Actuary", "financial_services"},
		{"Reinsurance Analyst", "financial_services"},
		{"Medical Stop Loss Claims Auditor", "financial_services"},
		{"Legal Claims Professional", "financial_services"},
		{"Ausbildung Kaufmann für Versicherungen und Finanzanlagen (m/w/d)", "financial_services"},

		// Investment, markets, risk and financial crime.
		{"Wealth Manager", "financial_services"},
		{"Investment Banking Analyst - Technology, Media & Telecom", "financial_services"},
		{"Asset Management - Client Advisor - Associate", "financial_services"},
		{"Equity Trader", "financial_services"},
		{"Market Risk Analyst", "financial_services"},
		{"KYC Analyst", "financial_services"},
		{"Fraud Investigator", "financial_services"},

		// The company's own books stay finance.
		{"Chief Financial Officer", "finance"},
		{"Senior Accountant", "finance"},
		{"Treasury Analyst", "finance"},
		{"Internal Audit Manager", "finance"},
		{"Fund Accountant", "finance"},
		{"Corporate Finance Analyst", "finance"},
		{"Finance Executive", "finance"},
		{"Director of Finance", "finance"},
		{"Tax Senior", "finance"},
		{"Audit Associate", "finance"},
		{"Credit Control Officer", "finance"},
		{"Credit & Collections Specialist", "finance"},
		{"Financial Planning & Analysis Manager", "finance"},
		{"Supplier Payments Senior Clerk", "finance"},
		{"Billing & Payments Specialist", "finance"},
		{"Tax & Legal Services - Corporate Tax", "finance"},

		// Also where the title names the bank, the lender or the insurer.
		{"Finance Business Partner - Reinsurance", "finance"},
		{"VP Finance - Banca Digital", "finance"},
		{"Analista Contábil - Banca", "finance"},
		{"Internal Auditor - Banking", "finance"},
		{"Premiums Auditor - Insurance", "finance"},
		{"Legal Debt Recovery Officer", "finance"},
		{"Legal Collections Specialist", "finance"},
	}
	for _, c := range cases {
		if got := Parse(c.title).Category; got != c.want {
			t.Errorf("Parse(%q).Category = %q, want %q", c.title, got, c.want)
		}
	}
}

// TestParse_FinanceTailYields pins what a weak money word must not decide: a craft the rest of
// the dictionary reads, software built for the field, and the phrases in which the word means
// something else.
func TestParse_FinanceTailYields(t *testing.T) {
	cases := []struct{ title, want string }{
		{"Backend Engineer, Payments", "backend"},
		{"Product Manager - Lending", "product"},
		{"Data Analyst, Fraud", "data_analytics"},
		{"Insurance Sales Agent", "sales"},
		{"Vertriebsmitarbeiter Versicherungen (m/w/d)", "sales"},
		{"AML Compliance Officer", "legal"},
		{"Structured Finance Attorney", "legal"},
		{"Business Analyst - Trade Finance", "business_analysis"},

		{"Software Engineer, Payments", "software_engineering"},
		{"Payments Engineer", ""},
		{"Product Engineer - Trade Finance", ""},
		{"Lead Decision Scientist - Investments", ""},
		{"SAP Finance Lead", ""},
		{"Testmanager Versicherung (m/w/d)", "qa"},
		{"SAP Berater Versicherung", ""},
		{"IT-Architekt Versicherungen", ""},
		{"Softwarearchitekt Versicherung", ""},
		{"Datenanalyst Versicherungen", ""},
		{"Datenbankberater (m/w/d)", ""},

		{"Ingeniero de Seguridad (Hibrido Quito)(Exp en Banca)", ""},

		{"Head of Legal", "legal"},
		{"Legal Consultant - Insurance", "legal"},
		{"Advogado - Banca", "legal"},
		{"Legal Entity Management Associate - Banking", ""},
		{"Insurance Defense Associate", "legal"},
		{"Payments Counsel", "legal"},
		{"Staff Counsel Legal Collections", "legal"},
		{"Insurance Producer - Lubbock, TX", "sales"},
		{"Insurance Verification Specialist", "healthcare"},
		{"Media Trader", "marketing"},
		{"IT Audit Consultant", "security"},

		{"Bank Healthcare Assistant", ""},
		{"Main Banker (Full Time)", ""},
		{"Credit Clerk Cage - Full Time", ""},
		{"Armed Bank Officer - NM", "public_safety"},
		{"Armed Security Bank Officer", "public_safety"},
		{"Blood Bank Manager", "healthcare"},
		{"Asset Management Technician", ""},
		{"Warranty Claims Administrator", ""},
		{"Financial Aid Advisor", ""},
		{"Responsable de pension de famille", ""},
		{"ESL Instructor, Non-Credit", ""},
		{"College Credit Plus Coordinator", ""},
		{"Investment Casting Operator", ""},
		{"Senior Health Equity Analyst", ""},
		{"Quality Audit Specialist", ""},
		{"Card Room Attendant", "hospitality"},
	}
	for _, c := range cases {
		if got := Parse(c.title).Category; got != c.want {
			t.Errorf("Parse(%q).Category = %q, want %q", c.title, got, c.want)
		}
	}
}

// TestCategories_FinanceTail pins that a CV reads the tail as a title does: only on a line that
// names nothing else.
func TestCategories_FinanceTail(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"Head of Digital Banking", []string{"financial_services"}},
		{"Product Manager with ten years in payments and lending", []string{"product"}},
		{"Payments Engineer", nil},
		{"Internal Auditor - Banking", []string{"finance"}},
		{"Legal Debt Recovery Officer", []string{"finance"}},
		{"Accountant\nHead of Retail Banking", []string{"finance", "financial_services"}},
		{"Lập trình viên Payments", []string{"software_engineering"}},
	}
	for _, c := range cases {
		if got := Categories(c.text); !slices.Equal(got, c.want) {
			t.Errorf("Categories(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}
