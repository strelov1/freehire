package classify

import "testing"

// TestParse_ProductLeadership pins the product craft's leadership titles, which never say
// "product manager", and the functions their prefixed forms would otherwise swallow.
func TestParse_ProductLeadership(t *testing.T) {
	cases := []struct{ title, wantCategory, why string }{
		{"Head of Product", "product", "resolved nothing before"},
		{"Founding Head of Product", "product", ""},
		{"Head of Product, Monetization", "product", ""},
		{"Head of Product Management", "product", ""},
		{"Director of Product", "product", ""},
		{"Senior Director of Product Management", "product", ""},
		{"Director, Product Management", "product", ""},
		{"Product Director - AI Infrastructure Platforms", "product", ""},
		{"VP of Product", "product", ""},
		{"VP, Product", "product", ""},
		{"VP Product", "product", ""},
		{"Vice President of Product", "product", ""},
		{"Vice President, Product Management", "product", ""},
		{"Chief Product Officer", "product", ""},
		{"Chief Product Officer (CPO)", "product", ""},
		{"Chief Product & Technology Officer", "product", ""},
		{"Product Lead", "product", ""},
		{"Senior Product Lead", "product", ""},
		{"Technical Product Lead", "product", ""},
		{"Product Leader", "product", ""},
		{"Product Team Lead", "product", ""},
		{"Product Management Intern", "product", ""},
		{"Product Lead, Deposits", "product", "a field word in a fallback read it as logistics"},
		{"Директор по продукту", "product", ""},
		{"Руководитель продукта", "product", ""},

		{"Head of Product Marketing", "marketing", "the earlier craft alias still wins"},
		{"Head of Product Design", "design", ""},
		{"Product Design Lead", "design", ""},
		{"Head of Product Support", "support", ""},
		{"Head of Production", "", "a different word"},

		{"Head of Product Security", "security", "pinned ahead of the prefixed form"},
		{"Product Security Lead", "security", ""},
		{"Vice President, Product Control", "finance", "investment banking's P&L control"},
		{"Vice President, Product Tax Advisory - Germany", "finance", ""},
		{"Head of Product Costing and Master Data (w/m/d)", "finance", ""},
		{"Product Counsel", "legal", ""},
		{"Head of Product Legal", "legal", ""},
		{"Director of Product Analytics", "data_analytics", ""},

		{"Head of Product Engineering", "", "hardware as often as software"},
		{"Director of Product Development", "", "physical-goods R&D as often as software"},
		{"Head of Product Compliance", "", ""},
		{"Product Lead Engineer", "", ""},
		{"Payments - Head of Product Solutions Specialists", "", "a banking sales desk"},

		{"CPO", "", "most bare CPO titles are the prosthetist-orthotist credential"},
		{"Certified Prosthetist Orthotist (CPO)", "", ""},
		{"嵌入式软硬件平台-Head of Product Test", "embedded", "the Chinese block keeps its answer"},
		{"Consultor SAP CO (Senior) – Product Costing / S/4HANA", "solutions_engineering", "the Spanish fallback keeps its answer"},
	}
	for _, tc := range cases {
		if got := Parse(tc.title).Category; got != tc.wantCategory {
			t.Errorf("Parse(%q).Category = %q, want %q %s", tc.title, got, tc.wantCategory, tc.why)
		}
	}
}
