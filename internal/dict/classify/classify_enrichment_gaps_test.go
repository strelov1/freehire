package classify

import "testing"

func TestCategorizeRolesFoundInEnrichmentAudit(t *testing.T) {
	for _, tc := range []struct{ title, category string }{
		{"Microsoft Power Platform Developer", "software_engineering"},
		{"Senior SharePoint & Power Platform Developer", "software_engineering"},
		{"Lead Power Apps Developer", "software_engineering"},
		{"Lead Developer - Power Platform", "software_engineering"},
		{"Power Platform Engineer", "software_engineering"},
		{"Power Apps Engineer", "software_engineering"},
		{"Senior React JS Developer", "frontend"},
		{"Full Stack React JS Developer", "fullstack"},
		{"Database Reliability Engineer", "sre"},
		{"Database Administrator", "devops"},
		{"Power Platform", ""},
		{"Power Apps", ""},
	} {
		t.Run(tc.title, func(t *testing.T) {
			if category := Parse(tc.title).Category; category != tc.category {
				t.Errorf("category = %q, want %q", category, tc.category)
			}
		})
	}
}
