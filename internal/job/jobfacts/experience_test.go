package jobfacts

import "testing"

func TestExperienceYearsMin_EmployerAgeAndCandidateRetention(t *testing.T) {
	ptr := func(n int) *int { return &n }
	cases := []struct {
		name, desc string
		want       *int
	}{
		{"opening to join company", "We have an opening for a developer to join our company with 5+ years of experience.", ptr(5)},
		{"commercial experience in company", "Commercial experience in a product company of 3+ years.", ptr(3)},
		{"relative clause after growth", "We have grown and need someone who has coded for 5+ years.", ptr(5)},
		{"candidate joins team", "The ideal candidate who joins our team has 5+ years of Go experience.", ptr(5)},
		{"senior role offer", "With 5+ years of experience, we offer a senior role; otherwise, we offer a junior role.", ptr(5)},
		{"competitive starting salary", "With 5+ years of experience, we offer a competitive starting salary of $150,000.", ptr(5)},
		{"role in following sentence", "For 2 years, we have been building software. The role requires 5+ years of Go experience.", ptr(5)},
		{"competitive products", "With 20 years of experience, we offer competitive products to banks.", nil},
		{"software for candidates", "With 20 years of experience, we build software that helps candidates find jobs.", nil},
		{"tools for applicants", "With 20 years of experience, we develop tools for applicants.", nil},
		{"direct offer before relative clause", "With 5+ years of experience, we offer roles that help candidates.", ptr(5)},
		{"qualified candidates", "With 5+ years of experience, we offer qualified candidates a senior role.", ptr(5)},
		{"competitive pay", "With 5 years of experience, we offer competitive pay.", ptr(5)},
		{"role after employer history", "For 2 years, we have built software. This role requires 5+ years of Go.", ptr(5)},
		{"comma before role", "For 2 years, we have built software, and this role requires 5+ years of Go experience.", ptr(5)},
		{"conjunction before role", "For 2 years, we have built software and the position requires 5+ years of Go experience.", ptr(5)},
		{"contrast before search", "For 2 years, we have been building tools but we are looking for someone with 5+ years of Go experience.", ptr(5)},
		{"comma before requirement", "For 2 years, we have built apps, this position requires 5+ years of Go experience.", ptr(5)},
		{"semicolon after employer history", "For 2 years, we have built software; this role requires 5+ years of Go.", ptr(5)},
		{"company invitation", "Join a company with 20 years of experience developing modems.", nil},
		{"funding stage modifier", "We are a Series A company with 10 years of experience building developer tools.", nil},
		{"invitation with funding stage", "Join a Series A company with 10 years of experience building developer tools.", nil},
		{"candidate joins a company", "You will join a Series A company with 5+ years of backend experience.", ptr(5)},
		// Bare durations and additional employer-age phrasings.
		{"b2b company with experience", "X is a B2B SaaS company with 15 years of experience.", nil},
		{"employer appositive company with experience", "Acme, a B2B SaaS company with 15 years of experience, is hiring.", nil},
		{"employer subject copula company with experience", "The employer is a SaaS company with 15 years of experience.", nil},
		{"employer as company with experience", "As a B2B SaaS company with 15 years of experience, we build developer tools.", nil},
		{"employer leading company with experience", "We are a leading software company with 15 years of experience.", nil},
		{"company history more than", "We have more than 20 years of experience building network equipment.", nil},
		{"employer bare duration", "We have been building network equipment for 15 years.", nil},
		{"employer b2b bare duration", "We have been building B2B SaaS products for 15 years.", nil},
		{"employer contraction bare duration", "We've been developing cloud platforms for 12 years.", nil},
		{"company bare duration", "The company has served customers for 10 years.", nil},
		{"company operated bare duration", "Our company has operated for 20+ years.", nil},
		{"company in business bare duration", "Our company has been in business for 12 years.", nil},
		{"lead bare duration", "For 15 years, we have been building network equipment.", nil},
		{"company introduction", "With more than 15 years of experience, the company serves global banks.", nil},
		{"requirement after bare duration", "We have been building software for 15 years. You need 3+ years of Go.", ptr(3)},

		// HTML inline markup inside employer-age sentences must not break masking,
		// while HTML block elements keep headings from merging into candidate instructions.
		{"html company with strong years", "<p>X is an international company with <strong>20+ years</strong> of experience in developing modems.</p>", nil},
		{"html employer bold years", "<p>We have <b>over 20 years</b> of experience building network equipment.</p>", nil},
		{"html bare duration with inline tags", "<p>We have been building <em>network equipment</em> for <strong>15 years</strong>.</p>", nil},
		{"html intro with inline tags", "<p>With <strong>20+ years</strong> of experience, we help chipmakers solve hard problems.</p>", nil},
		{"html source wrap inside paragraph", "<p>X is an international company with\n<strong>20+ years</strong> of experience.</p>", nil},
		{"html nbsp inside employer age", "<p>Our company has 15&nbsp;years of experience in the market.</p>", nil},
		{"html employer age with requirement and preferred", "<p>Our <b>company</b> has <strong>20+ years</strong> of experience.</p><h3>Requirements</h3><ul><li>3+ years of Go</li></ul><h3>Nice to have</h3><ul><li>1 year of Rust</li></ul>", ptr(3)},
		{"html bold no experience", "<p><strong>No prior experience</strong> is required.</p>", ptr(0)},

		// Candidate clauses referencing the company must keep candidate years.
		{"come to the company with experience", "You must come to the company with 5+ years of software development experience.", ptr(5)},
		{"candidate coming to the company", "A candidate coming to the company with 5+ years of experience will own the stack.", ptr(5)},
		{"ideal candidate for the company", "The ideal candidate for the company with 5+ years of experience.", ptr(5)},
		{"enter the company with experience", "You must enter the company with 5+ years of software development experience.", ptr(5)},
		{"join the company with experience", "You will join the company with 5+ years of backend experience.", ptr(5)},
		{"come to modified company with experience", "You must come to the fast-growing company with 5+ years of software development experience.", ptr(5)},
		{"employer history then come to the company", "X is a B2B SaaS company with 15 years of experience. You must come to the company with 5+ years of software development experience.", ptr(5)},

		// Imperative candidate instructions must keep their years across line/block
		// boundaries and when following employer nouns or introductory clauses.
		{"candidate for our team", "The ideal candidate for our team has 5+ years of experience.", ptr(5)},
		{"instruction after heading newline", "Join our team\nHave 5+ years of Go experience.", ptr(5)},
		{"bring instruction after heading newline", "Join our team\nBring 5+ years of backend experience.", ptr(5)},
		{"instruction after who are we newline", "Who are we\nHave 5+ years of Go experience.", ptr(5)},
		{"instruction after html heading", "<h3>Join our team</h3><ul><li>Have 5+ years of Go experience.</li></ul>", ptr(5)},
		{"instruction after html company paragraph", "<p>About the company</p><p>With 5+ years of experience, you will own the service.</p>", ptr(5)},
		{"same-line instruction to join our team", "To join our team have 5+ years of Go experience.", ptr(5)},
		{"same-line bring instruction", "To join our team bring 5+ years of Go experience.", ptr(5)},
		{"same-line provide instruction", "When applying to the company provide 5 years of work history.", ptr(5)},
		{"instruction with duration after heading", "Join our team\nHave built distributed systems for 5+ years.", ptr(5)},
		{"introductory clause with instructions", "With 5+ years of experience, we provide instructions for the technical assessment.", ptr(5)},
		{"introductory clause with clear instructions", "With 5+ years of experience, we provide clear instructions for the coding exercise.", ptr(5)},
		{"provided instructions for years of experience", "We have provided instructions for 5+ years of experience.", ptr(5)},
		{"introductory clause offering candidate role", "With 5+ years of experience, we offer you a senior track.", ptr(5)},

		// "candidates with ..." before a company verb is about the candidate, not the employer.
		{"for candidates with experience", "For candidates with 5+ years of experience, we offer a competitive salary.", ptr(5)},
		{"candidates with experience clause", "Candidates with 5+ years of experience, our company provides full relocation.", ptr(5)},
		{"looking for candidates with experience", "We are looking for candidates with 5+ years of experience, we help them grow.", ptr(5)},
		{"seeking candidates with industry experience", "Seeking candidates with over 5 years of industry experience, our team builds modems.", ptr(5)},
		{"html candidates with experience", "<p>For candidates with <strong>5+ years</strong> of experience, we offer competitive pay.</p>", ptr(5)},

		// Hiring requests ("asked for", "looking for", role-scoped clauses) state candidate years.
		{"asked for bare years", "We have asked for 5+ years of experience.", ptr(5)},
		{"asked for over years", "We have asked for over 5 years of Go experience.", ptr(5)},
		{"company asked for years", "The company has asked for 3 years of Python.", ptr(3)},
		{"team asked for more than years", "Our team has asked for more than 4 years of backend experience.", ptr(4)},
		{"passive been asked for years", "We have been asked for 5+ years of experience.", ptr(5)},
		{"been looking for bare years", "We have been looking for 5+ years of experience.", ptr(5)},
		{"been looking for over years", "We have been looking for over 5 years in Go.", ptr(5)},
		{"looked for years", "We have looked for 5+ years of experience.", ptr(5)},
		{"designed role for years of experience", "We have designed this role for 5+ years of experience.", ptr(5)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ExperienceYearsMin(c.desc)
			switch {
			case got == nil && c.want == nil:
			case got == nil || c.want == nil:
				t.Errorf("ExperienceYearsMin(%q) = %v, want %v", c.desc, got, c.want)
			case *got != *c.want:
				t.Errorf("ExperienceYearsMin(%q) = %d, want %d", c.desc, *got, *c.want)
			}
		})
	}
}
