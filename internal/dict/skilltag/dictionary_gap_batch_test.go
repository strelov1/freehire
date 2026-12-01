package skilltag

import (
	"slices"
	"testing"
)

// TestDictionaryGapBatch covers the 2026-11 dictionary_gaps and LLM-unresolved batch: named
// libraries and products, plus quality and compliance acronyms that resolve in uppercase only.
func TestDictionaryGapBatch(t *testing.T) {
	for _, c := range []struct{ term, want string }{
		{"Celery", "celery"}, {"Axios", "axios"}, {"TypeORM", "typeorm"}, {"Storyblok", "storyblok"},
		{"LightGBM", "lightgbm"}, {"CatBoost", "catboost"}, {"Optuna", "optuna"}, {"DVC", "dvc"},
		{"DagsHub", "dagshub"}, {"BM25", "bm25"}, {"Twilio", "twilio"}, {"WireGuard", "wireguard"},
		{"OPNsense", "opnsense"}, {"Freshservice", "freshservice"}, {"OpenIAM", "openiam"},
		{"Wwise", "wwise"}, {"MetaSounds", "metasounds"}, {"Bitrix24", "bitrix24"}, {"amoCRM", "amocrm"},
		{"PRINCE2", "prince2"}, {"i18n", "internationalization"}, {"M365", "microsoft-365"},
		{"Material UI", "material-ui"}, {"Material-UI", "material-ui"}, {"MUI", "material-ui"},
		{"TanStack Query", "tanstack-query"}, {"React Query", "tanstack-query"},
		{"React Hook Form", "react-hook-form"}, {"Headless UI", "headless-ui"},
		{"Random Forest", "random-forest"}, {"BM25", "bm25"}, {"OpenAI Whisper", "whisper"},
		{"Ping Identity", "ping-identity"}, {"WSO2 Identity Server", "wso2-identity-server"},
		{"Microsoft Identity Manager", "microsoft-identity-manager"}, {"Apache Impala", "apache-impala"},
		{"draw.io", "draw-io"}, {"Google ADK", "google-adk"}, {"Agent Development Kit", "google-adk"},
		{"Archer GRC", "archer-grc"}, {"Power Pivot", "power-pivot"}, {"SAP IBP", "sap-ibp"},
		{"Microsoft 365", "microsoft-365"}, {"Office 365", "microsoft-365"},
		{"Google Sheets", "google-sheets"}, {"Microsoft PowerPoint", "powerpoint"},
		{"Palo Alto firewall", "palo-alto-networks"}, {"PAN-OS", "palo-alto-networks"},
		{"incident response", "incident-response"}, {"disaster recovery", "disaster-recovery"},
		{"user acceptance testing", "user-acceptance-testing"}, {"UAT", "user-acceptance-testing"},
		{"KYC", "kyc"}, {"GMP", "gmp"}, {"QMS", "quality-management-system"}, {"CAPA", "corrective-action"},
		{"Expo Go", "expo"}, {"midPoint identity", "midpoint"}, {"Group Policy Objects", "group-policy"},
	} {
		if got := Canonicalize([]string{c.term}); !slices.Contains(got, c.want) {
			t.Errorf("Canonicalize(%q) = %v, want %s", c.term, got, c.want)
		}
	}

	for _, c := range []struct{ text, want string }{
		{"Background jobs with Celery and Redis on Python.", "celery"},
		{"React app using Axios and TanStack Query for data fetching, Material UI for components.", "tanstack-query"},
		{"Train LightGBM and CatBoost models in Python; explain them with SHAP and tune with Optuna.", "shap"},
		{"Mobile apps in React Native with Expo and TypeScript.", "expo"},
		{"Transcribe calls with OpenAI Whisper and Python.", "whisper"},
		{"Run Python tooling to manage WireGuard tunnels and OPNsense firewalls.", "wireguard"},
		{"Complete user acceptance testing (UAT) with the business before release.", "user-acceptance-testing"},
		{"Perform KYC checks and AML screening for new clients.", "kyc"},
		{"Experience with GMP, CAPA and QMS in a pharmaceutical plant.", "gmp"},
		{"Experience with GMP, CAPA and QMS in a pharmaceutical plant.", "quality-management-system"},
		{"Experience with GMP, CAPA and QMS in a pharmaceutical plant.", "corrective-action"},
		{"Maintain Group Policy Objects in Active Directory.", "group-policy"},
		{"Plan with SAP IBP and build models in Power Pivot.", "power-pivot"},
		{"Own the incident response runbooks and disaster recovery tests.", "disaster-recovery"},
		{"Maintain a PRINCE2 project plan; prepare Microsoft 365 reports.", "microsoft-365"},
	} {
		if got := Parse(c.text); !slices.Contains(got, c.want) {
			t.Errorf("Parse(%q) = %v, want %s", c.text, got, c.want)
		}
	}

	for _, c := range []struct{ text, not string }{
		{"Whisper quietly to the guests while Python scripts run.", "whisper"},
		{"We exhibit at the expo in Dubai this spring.", "expo"},
		{"Estimate the midpoint of the range with Python.", "midpoint"},
		{"Manage group policy renewals for insurance clients.", "group-policy"},
		{"Call our DDD 11 office; Python is a plus.", "domain-driven-design"},
		{"We use kyc, capa and qms in lowercase chat.", "kyc"},
		{"We use kyc, capa and qms in lowercase chat.", "corrective-action"},
		{"Retail analyst: AI-powered merchandising, KYC and GMP checks.", "ai"},
		{"Nurse: Microsoft 365 and Google Sheets for scheduling, React quickly to emergencies.", "react"},
		{"Mui bonito: Vietnamese mui.", "material-ui"},
		{"Prepare carrots, celery and onions.", "celery"},
		{"Office administrator: M365 and CRM.", "crm"},
		{"Office administrator: O365, PRINCE2 and CRM.", "crm"},
	} {
		if got := Parse(c.text); slices.Contains(got, c.not) {
			t.Errorf("Parse(%q) = %v, must not contain %s", c.text, got, c.not)
		}
	}

	// Category-scoped acronyms: resolve only in the postings that use them as a method.
	for _, c := range []struct{ text, category, want string }{
		{"Experience with DDD and event sourcing.", "backend", "domain-driven-design"},
		{"Apply SPC charts on the production line.", "manufacturing", "statistical-process-control"},
		{"Lead 8D investigations for customer complaints.", "manufacturing", "8d"},
	} {
		if got := Parse(c.text, WithAcronymCategory(c.category)); !slices.Contains(got, c.want) {
			t.Errorf("Parse(%q, %s) = %v, want %s", c.text, c.category, got, c.want)
		}
		if got := Parse(c.text); slices.Contains(got, c.want) {
			t.Errorf("Parse(%q) without category = %v, must not contain %s", c.text, got, c.want)
		}
	}
	for _, text := range []string{"Call our DDD 11 office; Python is a plus.", "Contato: DDD (21) 9999-0000, Go backend."} {
		if got := Parse(text, WithAcronymCategory("backend")); slices.Contains(got, "domain-driven-design") {
			t.Errorf("Parse(%q, backend) = %v: a telephone area code is not DDD", text, got)
		}
	}
	if got := Parse("DDD\n12-factor applications in Go", WithAcronymCategory("backend")); !slices.Contains(got, "domain-driven-design") {
		t.Errorf("DDD before a line break = %v, want domain-driven-design", got)
	}
}
