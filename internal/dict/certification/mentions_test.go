package certification

import (
	"slices"
	"strings"
	"testing"
)

func TestMentioned(t *testing.T) {
	cases := []struct {
		name, title, text string
		want              []string
	}{
		{"nothing", "Learn to cook", "A course about soup.", nil},
		{"exam code in the text", "Data Modeling", "A way to prepare for the Microsoft PL-300 exam.", []string{"data-analyst-associate"}},
		{"exam code in the title", "AZ-305: Design business continuity solutions", "", []string{"azure-solutions-architect"}},
		{
			"full name and exam code of one programme",
			"AWS Foundations",
			"Through the lens of the AWS Certified Solutions Architect Associate (SAA-C03) exam.",
			[]string{"aws-solutions-architect"},
		},
		{
			"the longest name wins",
			"Exam Prep: AWS Certified Solutions Architect – Professional", "",
			[]string{"aws-solutions-architect-professional"},
		},
		{"a name with a plus", "Networking", "It prepares for CompTIA Network+.", []string{"comptia-network-plus"}},
		{"an acronym in the title", "CISSP Domain 3: Security Architecture", "", []string{"cissp"}},
		{"a hyphenated acronym in the title", "SHRM-CP Exam Prep", "", []string{"shrm-cp"}},
		{"a marked acronym", "PMP® Cost Management", "", []string{"pmp"}},
		{"an acronym only in the text", "Security Fundamentals", "Read CISA's list and the ITIL books; a PMP holder earns PDUs.", nil},
		{"a lower-case word that spells an acronym", "Ceh and cia", "", nil},
		{"a programme called fundamentals, named in the title", "Microsoft Azure Fundamentals: Describe cloud concepts", "", []string{"azure-fundamentals"}},
		{"the same words in the text are a topic", "Web apps", "You will learn Azure fundamentals.", nil},
		{"a job title in the text", "Careers", "Work as an AWS solutions architect.", nil},
		{"another credential of a similar name", "Agile", "Part of the Microsoft Project Management Professional Certificate.", nil},
		{"the programme itself", "Agile", "Get ready for the Project Management Professional exam.", []string{"pmp"}},
		{"a generic phrase", "Start here", "Get certified in cybersecurity.", nil},
		{"a specialty, named in the text", "SAP", "Moves you towards Azure for SAP Workloads Specialty.", []string{"azure-for-sap-workloads-specialty"}},
		{"a name Microsoft qualifies", "Agents", "Prepare for GitHub Certified: Agentic AI Developer.", []string{"agentic-ai-developer"}},
		{"the same name as a topic", "Agents", "Become an agentic AI developer.", nil},
		{"a code in emphasis", "Parts", "Prepare for _AZ-900_.", []string{"azure-fundamentals"}},
		{"a code qualifying a word", "Parts", "An AZ-900-level overview.", []string{"azure-fundamentals"}},
		{"a code inside an identifier", "Parts", "See AZ-900_v2.", nil},
		{"a code glued to letters", "Parts", "Order part fooAZ-900bar.", nil},
		{"a code inside a longer one", "Parts", "Order part X-AZ-900-7 or az-900 today.", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Mentioned(tc.title, tc.text); !slices.Equal(got, tc.want) {
				t.Errorf("Mentioned(%q, %q) = %v, want %v", tc.title, tc.text, got, tc.want)
			}
		})
	}
}

// Every slug a mention can produce is one the dictionary already names, so an exam code
// cannot point at a certification page that no name reaches.
func TestMentionTablesKeepToTheDictionary(t *testing.T) {
	known := map[string]bool{}
	for _, table := range []map[string]string{aliases, catalogueAliases, microsoftAliases} {
		for _, slug := range table {
			known[slug] = true
		}
	}
	for code, slug := range examCodes {
		if !known[slug] {
			t.Errorf("exam %s: %q has no name in the dictionary", code, slug)
		}
		if code != strings.ToUpper(code) {
			t.Errorf("exam %s: a code is written in capitals", code)
		}
	}
	for _, a := range titleAcronyms {
		if len(CanonicalizeListed([]string{a})) != 1 {
			t.Errorf("acronym %q is not in the dictionary", a)
		}
	}
	for _, n := range append(slices.Clone(textNames), titleOnlyNames...) {
		if len(CanonicalizeListed([]string{n})) != 1 {
			t.Errorf("name %q is not in the dictionary", n)
		}
	}
}

// A lookup collapses hyphens, underscores and spaces, so a key that holds one is never found.
func TestAliasKeysAreNormalized(t *testing.T) {
	for _, table := range []map[string]string{aliases, catalogueAliases, microsoftAliases} {
		for name := range table {
			if name != normalize(name) {
				t.Errorf("alias %q is looked up as %q", name, normalize(name))
			}
		}
	}
}
