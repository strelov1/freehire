package skilltag

import (
	"slices"
	"strings"
	"testing"
)

func TestParse_NoCodeAutomationTools(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		want   []string
		absent []string
	}{
		{"make domain", "Build scenarios in Make.com and maintain our Airtable base.", []string{"make-com", "airtable"}, nil},
		{"make old name", "Experience with Integromat or similar tools.", []string{"make-com"}, nil},
		{"make in a tool list", "You have shipped automations in Zapier, Make or n8n.", []string{"make-com", "zapier", "n8n"}, nil},
		{"make leading a list", "Tools: Make / Zapier.", []string{"make-com", "zapier"}, nil},
		{"make the verb", "Make an impact. You will make decisions fast with Zapier dashboards.", []string{"zapier"}, []string{"make-com"}},
		{"make beside spaced gohighlevel", "Tools: Make / Go High Level.", []string{"make-com", "gohighlevel"}, nil},
		{"make beside highlevel crm", "HighLevel CRM, Make and Zapier.", []string{"make-com", "gohighlevel", "zapier"}, nil},
		{"make verb after a tool item", "Experience with Zapier, Make sure records stay current.", []string{"zapier"}, []string{"make-com"}},
		{"make verb after joined markup", "Experience with Zapier</li><li>Make sure records stay current.", []string{"zapier"}, []string{"make-com"}},
		{"make beside bare high level", "A high level, Make sure it works.", nil, []string{"make-com", "gohighlevel"}},
		{"make beside workato", "Tools: Make and Workato.", []string{"make-com", "workato"}, nil},
		{"workato beside make", "Tools: Workato and Make.", []string{"make-com", "workato"}, nil},
		{"make after a semicolon", "Tools: Zapier; Make", []string{"make-com", "zapier"}, nil},
		{"make before a semicolon", "Tools: Make; Zapier", []string{"make-com", "zapier"}, nil},
		{"make in html list items", "<ul><li>Zapier</li><li>Make</li><li>n8n</li></ul>", []string{"make-com", "zapier", "n8n"}, nil},
		{"make in plain text lines", "Tools:\nZapier\nMake\n", []string{"make-com", "zapier"}, nil},
		{"make verb before and", "Use Zapier, Make and test flows.", []string{"zapier"}, []string{"make-com"}},
		{"make verb inline tag", "Experience with Zapier, <b>Make</b> sure records stay current.", []string{"zapier"}, []string{"make-com"}},
		{"make lowercase beside zapier", "We use zapier, make sure flows run.", []string{"zapier"}, []string{"make-com"}},
		{"gohighlevel run together", "Set up GoHighLevel funnels and pipelines.", []string{"gohighlevel"}, nil},
		{"gohighlevel spaced", "Go High Level CRM specialist needed.", []string{"gohighlevel"}, nil},
		{"highlevel crm", "Manage clients in HighLevel CRM.", []string{"gohighlevel"}, nil},
		{"high level prose", "A high level overview of our goals; go high with ambition.", nil, []string{"gohighlevel"}},
		{"workflow automation", "Own workflow automation across sales and support.", []string{"workflow-automation"}, nil},
		{"no-code automation", "No-code automation specialist (part-time).", []string{"workflow-automation"}, nil},
		{"business process automation", "Drive business process automation with UiPath.", []string{"workflow-automation"}, nil},
		{"industrial automation is not workflow automation", "PLC programming for factory automation with Siemens TIA.", nil, []string{"workflow-automation"}},
		{"test automation is not workflow automation", "Test automation with Selenium and Python.", []string{"test-automation"}, []string{"workflow-automation"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(c.text)
			for _, w := range c.want {
				if !slices.Contains(got, w) {
					t.Errorf("Parse(%q) = %v, want %q", c.text, got, w)
				}
			}
			for _, a := range c.absent {
				if slices.Contains(got, a) {
					t.Errorf("Parse(%q) = %v, must not contain %q", c.text, got, a)
				}
			}
		})
	}
}

// A discipline phrase must not vouch for the gated broad tags: "workflow automation" alone is
// not a technical posting, so it cannot lift "ai" or "crm".
func TestParse_WorkflowAutomationDoesNotCorroborate(t *testing.T) {
	got := Parse("AI-driven workflow automation for our CRM team.")
	for _, a := range []string{"ai", "crm"} {
		if slices.Contains(got, a) {
			t.Errorf("Parse = %v, must not contain %q", got, a)
		}
	}
}

// A structured skill list is joined with line breaks, so each name stays its own item.
func TestParse_MakeInAStructuredSkillList(t *testing.T) {
	got := Parse(strings.Join([]string{"Zapier", "Make", "n8n"}, "\n"), WithSkillList())
	if !slices.Contains(got, "make-com") {
		t.Errorf("Parse = %v, want make-com", got)
	}
}
