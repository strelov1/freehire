package skilltag

import (
	"slices"
	"testing"
)

func TestSkillsFoundInEnrichmentAudit(t *testing.T) {
	for _, tc := range []struct{ text, skill string }{
		{"Build pipelines with GitLab CI/CD and Terraform.", "gitlab-ci"},
		{"CI tools include GitLab-CI and Jenkins.", "gitlab-ci"},
		{"Administer accounts in Microsoft 365, Entra ID and Intune.", "microsoft-365"},
		{"Manage our Microsoft Office 365 tenant.", "microsoft-365"},
		{"Migrate from O365 to Google Workspace.", "microsoft-365"},
		{"Support M365 users.", "microsoft-365"},
		{"Manage the migration from SAP ECC to SAP S/4HANA.", "sap-ecc"},
		{"DNS and IP address management using Infoblox.", "infoblox"},
		{"Develop cyber incident response playbooks.", "incident-response"},
		{"Conduct incident response and threat hunting.", "incident-response"},
		{"Lead <b>Security</b> incident response.", "incident-response"},
		{"Security\nincident response on call.", "incident-response"},
		{"Use AI coding assistants (e.g. Cursor, Claude Code, Copilot).", "cursor"},
		{"Develop with Claude Code, GitHub Copilot, Cursor, or similar.", "cursor"},
		{"Write tests using the Cursor IDE.", "cursor"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			if got := Parse(tc.text); !slices.Contains(got, tc.skill) {
				t.Errorf("Parse = %v, missing %q", got, tc.skill)
			}
		})
	}
}

func TestSkillAuditTermsNeedContextInProse(t *testing.T) {
	for _, tc := range []struct{ text, skill string }{
		{"Customize the mouse cursor with CSS.", "cursor"},
		{"Cursor behavior in CSS. Use Claude Code for test generation.", "cursor"},
		{"Practice emergency incident response for warehouse staff.", "incident-response"},
		{"Manage GitLab repositories and review merge requests.", "gitlab-ci"},
		{"Work in a bright office with large windows.", "microsoft-365"},
		{"Debug ECC memory errors.", "sap-ecc"},
		{"Microsoft 365 is required. React quickly to urgent requests.", "react"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			if got := Parse(tc.text); slices.Contains(got, tc.skill) {
				t.Errorf("Parse = %v, unexpectedly contains %q", got, tc.skill)
			}
		})
	}
}
