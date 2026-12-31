package classify

import "testing"

func TestSeniorityFromDescription(t *testing.T) {
	tests := []struct {
		name string
		desc string
		want string
	}{
		// Positives — intent-anchored grade statements.
		{"head of via intent anchor", "We are looking for a Head of Engineering to lead the team.", "head"},
		{"vp of", "You will be our VP of Engineering.", "vp"},
		{"hiring a director", "We are hiring a Director to run the EMEA practice.", "director"},
		{"director of", "We are looking for a Director of Engineering.", "director"},
		{"chief officer", "We are looking for a Chief Technology Officer.", "c_level"},
		{"the hire outranks nobody", "Seeking a Director of Sales to work with our CTO.", "director"},
		{"join us as head of", "Join us as Head of Engineering.", "head"},
		{"join us as a head of", "Join us as a Head of Engineering.", "head"},
		{"senior vp", "We are hiring a Senior Vice President of Sales.", "vp"},
		{"executive vp", "We are hiring an Executive Vice President of Sales.", "vp"},
		{"a peer named alongside", "We are hiring a Director of Engineering alongside our CEO.", "director"},
		{"c-level role", "This is a C-level role reporting to the board.", "c_level"},
		{"principal engineer", "This is a principal engineer position.", "principal"},
		{"staff engineer", "Join us as a staff engineer.", "staff"},
		{"lead role", "This is a lead role on the platform team.", "lead"},
		{"looking for a lead", "We are looking for a lead developer.", "lead"},
		{"senior-level", "A senior-level backend opening.", "senior"},
		{"senior position", "This senior position is fully remote.", "senior"},
		{"looking for a senior", "We are looking for a senior engineer.", "senior"},
		{"mid-level", "A mid-level role with growth.", "middle"},
		{"entry-level", "An entry-level opportunity for grads.", "junior"},
		{"junior position", "This junior position suits new grads.", "junior"},
		{"internship", "A summer internship in our Berlin office.", "intern"},

		// Priority — a higher grade wins when two appear.
		{"principal beats senior", "A principal engineer mentoring senior staff.", "principal"},

		// Trap negatives — incidental prose that must NOT set a grade.
		{"senior management", "You will collaborate with senior management.", ""},
		{"lead the team", "You will lead the team of five engineers.", ""},
		{"junior colleagues", "Mentor junior colleagues across the org.", ""},
		// A junior grade the role MENTORS is the people around it, not the role. The first
		// is verbatim from a prod "Backend Software Engineer 3" posting that served as junior.
		{"mentor for junior-level", "<li>Serves as a guide and mentor for junior-level software " +
			"development engineers.</li>", ""},
		{"coaching entry-level", "You will be coaching entry-level analysts on our methods.", ""},
		{"supervise interns", "Supervise the internship program and its cohort.", ""},
		{"mentoring in an earlier sentence", "Mentoring is part of our culture. This is an " +
			"entry-level position.", "junior"},
		{"mentoring in an earlier list item", "<li>Mentor peers</li><li>Entry-level position</li>", "junior"},
		{"mentoring on an earlier plain-text line", "- Mentor peers\n- Entry-level position", "junior"},
		{"mentorship is a benefit, not a role", "We offer mentorship in this entry-level position.", "junior"},
		{"entity semicolon is not a clause break", "Mentor&nbsp;junior-level engineers.", ""},
		{"past-tense mentoring", "You have mentored junior-level engineers.", ""},
		{"entity-separated mentor beyond the window", "Mentor&nbsp;staff&nbsp;while&nbsp;you&nbsp;" +
			"grow&nbsp;in&nbsp;this&nbsp;entry-level position", "junior"},
		{"inline tag inside the governed phrase", "Mentor <strong>junior-level</strong> engineers.", ""},
		{"our staff", "We care deeply about our staff and culture.", ""},
		{"principal component analysis", "Experience with principal component analysis.", ""},
		{"report to head of", "You will report to the Head of Product.", ""},
		{"report to vp of", "You will report to our VP of Sales.", ""},
		{"the boss behind the comma", "We are looking for a Director of Sales, supporting our CEO.", "director"},
		{"the boss after under", "We are hiring a Director of Sales under our CEO.", "director"},
		{"the boss after directly", "We are looking for a Head of Marketing directly under the CEO.", "head"},
		{"hiring as experience", "You have experience hiring a Director of Sales and building a team.", ""},
		{"a function behind the comma", "We are looking for a Vice President, Accounting to run our books.", "vp"},
		{"the chief officer's team", "You will advise the Chief Technology Officer.", ""},
		{"previous experience", "Previous experience as a Vice President is required.", ""},
		{"a craft", "We are looking for a Director of Photography. The CEO will meet you.", ""},
		{"an assistant", "We are hiring a Director's Assistant.", ""},
		{"a chief of a craft", "We are seeking a Chief Engineer to lead the plant.", ""},
		{"years of experience", "We require 5+ years of experience in Go.", ""},
		{"senior level of commitment", "We expect a senior level of commitment.", ""},
		{"no grade phrase", "Build resilient payment systems with us.", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SeniorityFromDescription(tt.desc); got != tt.want {
				t.Errorf("SeniorityFromDescription(%q) = %q, want %q", tt.desc, got, tt.want)
			}
		})
	}
}

func TestNonTechFromDescription(t *testing.T) {
	tests := []struct {
		name string
		desc string
		want string
	}{
		// Positives — anchored non-technical role statements.
		{"sales representative", "We are hiring a sales representative for the DACH region.", "sales"},
		{"account executive", "This is an account executive role selling to enterprise.", "sales"},
		{"business development rep", "Join us as a business development representative.", "sales"},
		{"marketing manager", "We are looking for a marketing manager.", "marketing"},
		{"content marketing", "A content marketing specialist opening.", "marketing"},
		{"social media manager", "Hiring a social media manager for our brand.", "marketing"},
		{"seo specialist", "We need an SEO specialist to grow organic traffic.", "marketing"},
		{"customer support", "We are hiring a customer support representative.", "support"},
		{"customer success", "This customer success manager owns renewals.", "support"},
		{"office manager", "We are hiring an office manager for our Berlin HQ.", "operations"},
		{"operations manager", "This is an operations manager position.", "operations"},
		{"hr manager", "Hiring an HR manager to build the people team.", "hr"},
		// No function is named, and there is no management category to fall back to.
		{"general manager", "Seeking a general manager for the new market.", ""},

		// Trap negatives — incidental prose that must NOT set a category.
		{"sales team incidental", "Collaborate with our sales team on integrations.", ""},
		{"support engineers incidental", "Work closely with our support engineers.", ""},
		{"marketing org incidental", "Join our marketing org as a backend engineer.", ""},
		{"bare support", "We offer great support and a strong culture.", ""},

		// Tech-adjacent roles are explicitly excluded (never mislabel a tech job).
		{"sales engineer excluded", "We are hiring a sales engineer.", ""},
		{"solutions engineer excluded", "This is a solutions engineer role.", ""},
		{"engineering manager excluded", "We are hiring an engineering manager.", ""},
		{"product manager excluded", "Join us as a product manager.", ""},
		{"project manager excluded", "Seeking a project manager for the platform.", ""},
		{"data engineering manager excluded", "We are hiring a data engineering manager.", ""},
		// The help desk is it_support, a technical category this detector never emits.
		{"help desk excluded", "We are hiring a help desk technician.", ""},

		// Topic mentions (a skill/outcome/tool, not a role) must NOT set a category —
		// they appear in the prose of unrelated roles.
		{"digital marketing skill mention", "Familiarity with digital marketing tools is a plus.", ""},
		{"customer success outcome", "You will drive customer success across our platform.", ""},
		{"help desk software mention", "Integrate with popular help desk software like Zendesk.", ""},

		// The detector resolves no technical category, and empty is empty.
		{"tech role stays empty", "Build resilient backend systems in Go.", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NonTechFromDescription(tt.desc); got != tt.want {
				t.Errorf("NonTechFromDescription(%q) = %q, want %q", tt.desc, got, tt.want)
			}
		})
	}
}
