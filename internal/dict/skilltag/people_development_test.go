package skilltag

import (
	"slices"
	"testing"
)

// The people-development craft, in English and Danish.
func TestParse_PeopleDevelopmentCraft(t *testing.T) {
	cases := []struct{ text, want string }{
		{"You bring 5+ years of change management experience.", "change-management"},
		{"Strong change leadership and stakeholder skills.", "change-management"},
		{"Du har erfaring med forandringsledelse i en kompleks organisation.", "change-management"},
		{"Som forandringsleder driver du implementeringen.", "change-management"},
		{"Prosci certification is a plus.", "prosci"},
		{"Familiar with the ADKAR model.", "prosci"},
		{"An experienced facilitator of senior leadership offsites.", "facilitation"},
		{"Excellent workshop facilitation skills.", "facilitation"},
		{"Du er stærk i facilitering af workshops.", "facilitation"},
		{"Vi søger en erfaren proceskonsulent.", "facilitation"},
		{"Background in learning design for blended programmes.", "learning-design"},
		{"Erfaring med læringsdesign og digitale læringsforløb.", "learning-design"},
		{"Instructional design experience (ADDIE, SAM).", "instructional-design"},
		{"Work with our instructional designers on e-learning.", "instructional-design"},
		{"Apply the ADDIE model to new courses.", "instructional-design"},
		{"You will own leadership development for 400 managers.", "leadership-development"},
		{"Du får ansvar for lederudvikling og talentprogrammer.", "leadership-development"},
		{"Design og afvikling af lederudviklingsforløb.", "leadership-development"},
		{"A background in organizational development or HR.", "organisational-development"},
		{"Lead organisational effectiveness reviews.", "organisational-development"},
		{"Erfaring med organisationsudvikling er et krav.", "organisational-development"},
		{"Vi søger en OD-konsulent til vores HR-team.", "organisational-development"},
		{"Set and track team OKRs every quarter.", "okrs"},
		{"Experience with objectives and key results.", "okrs"},
		{"Run service design sprints with frontline staff.", "service-design"},
		{"Lead systems and service design for citizen services.", "service-design"},
		{"Experience with change management tools such as Prosci and ADKAR.", "change-management"},
		{"Du har baggrund i servicedesign.", "service-design"},
		{"Training in applied improvisation is welcome.", "applied-improv"},
		{"Lead stakeholder engagement across the region.", "stakeholder-management"},
		{"Du er god til interessenthåndtering.", "stakeholder-management"},
		{"We are hiring an AI Change Manager.", "ai-enablement"},
		{"Lead AI change management for the operations teams.", "ai-enablement"},
		{"Drive AI adoption across the company.", "ai-enablement"},
		{"Own AI enablement for every business unit.", "ai-enablement"},
	}
	for _, tc := range cases {
		if got := Parse(tc.text); !slices.Contains(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want it to contain %q", tc.text, got, tc.want)
		}
	}
}

// Engineering and other postings that spell an alias and mean another thing.
func TestParse_PeopleDevelopmentHomonyms(t *testing.T) {
	cases := []struct{ text, unwanted string }{
		{"Follow ITIL incident, problem and change management processes.", "change-management"},
		{"Experience with incident and change management in ServiceNow.", "change-management"},
		{"Own change and release management for the platform.", "change-management"},
		{"Run IT change management and the CAB.", "change-management"},
		{"Database change management with Liquibase.", "change-management"},
		{"Log every deployment in the change management system.", "change-management"},
		{"Maintain our change management tooling in ServiceNow.", "change-management"},
		{"Engineering change management in Teamcenter.", "change-management"},
		{"Strong REST API and service design skills.", "service-design"},
		{"Microservice design and service design patterns.", "service-design"},
		{"Design backend APIs using microservice service design.", "service-design"},
		{"Machine learning design reviews for ranking models.", "learning-design"},
		{"Integrate with our payment facilitator partners.", "facilitation"},
		{"We comply with anti-bribery law and forbid facilitation payments.", "facilitation"},
		{"Trade facilitation and customs clearance.", "facilitation"},
		{"We offer leadership development opportunities.", "leadership-development"},
		{"Experience with Kafka and data pipelines in okr. Praha-východ.", "okrs"},
		{"Please ask for Addie at the front desk.", "instructional-design"},
		{"Change request handling via Jira.", "change-management"},
	}
	for _, tc := range cases {
		if got := Parse(tc.text); slices.Contains(got, tc.unwanted) {
			t.Errorf("Parse(%q) = %v, must not contain %q", tc.text, got, tc.unwanted)
		}
	}
}

// A method names the posting's subject, never a technology, so it must not lift the gate
// off an ambiguous word: "AI" here is prose, not a requirement.
func TestParse_PeopleDevelopmentDoesNotCorroborate(t *testing.T) {
	got := Parse("Lead change management and workshop facilitation as we bring in AI.")
	if slices.Contains(got, "ai") {
		t.Errorf("Parse = %v, the change vocabulary must not corroborate ai", got)
	}
	if got := Parse("Lead stakeholder engagement as we bring in AI."); slices.Contains(got, "ai") || !slices.Contains(got, "stakeholder-management") {
		t.Errorf("Parse = %v, want stakeholder-management without ai", got)
	}
	for _, c := range []string{"change-management", "facilitation"} {
		if !slices.Contains(got, c) {
			t.Errorf("Parse = %v, want %q", got, c)
		}
	}
}
