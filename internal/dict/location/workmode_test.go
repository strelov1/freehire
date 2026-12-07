package location

import "testing"

func TestWorkModeFromDescription(t *testing.T) {
	tests := []struct {
		name string
		desc string
		want string
	}{
		// Positives — clear, anchored phrases.
		{"fully remote", "This is a fully remote position open to anyone.", "remote"},
		{"remote-first", "We are a remote-first company.", "remote"},
		{"100 percent remote", "The role is 100% remote.", "remote"},
		{"work from anywhere", "You can work from anywhere in the EU.", "remote"},
		{"remote position", "Remote position with occasional travel.", "remote"},
		// The home-working register admin/VA postings actually use, added for
		// nontech-derive-coverage — see
		// docs/superpowers/specs/2026-09-19-nontech-derive-coverage-design.md.
		{"work from home", "This is a work from home position.", "remote"},
		{"work-from-home", "We are hiring for a work-from-home role.", "remote"},
		{"home-based", "This is a home-based position covering the East Coast.", "remote"},
		{"home based", "This is a home based position covering the East Coast.", "remote"},
		{"telecommute", "Employees may telecommute from anywhere in the US.", "remote"},
		{"virtual position", "This is a virtual position with flexible hours.", "remote"},
		{"hybrid role", "This is a hybrid role based in Berlin.", "hybrid"},
		{"hybrid working", "We offer hybrid working arrangements.", "hybrid"},
		{"days in the office", "You will spend 3 days in the office each week.", "hybrid"},
		{"on-site only", "This job is on-site only.", "onsite"},
		{"must be on-site", "Candidates must be on-site in our HQ.", "onsite"},
		{"in-office position", "An in-office position in Munich.", "onsite"},
		{"full-time onsite", "Full-Time Onsite - Monday to Friday", "onsite"},
		{"full time onsite", "Full Time Onsite - Monday to Friday", "onsite"},
		// A negation earlier in the same clause withdraws the statement.
		{"negated full-time onsite", "This job does not require full-time onsite attendance.", ""},
		{"negated full time onsite", "This is not a full time onsite job.", ""},
		{"negation in an earlier clause", "We are not a full-time onsite company. This role is full-time onsite.", "onsite"},

		// Priority — hybrid beats remote when both appear.
		{"hybrid beats remote", "A hybrid role with some remote days.", "hybrid"},

		// "work from anywhere" qualifier guard (freehire#2696) — real prod sentences.
		// A bounded-duration qualifier ("up to") near the phrase means it is stating a
		// travel/PTO perk, not the posting's own arrangement, so it must not fill remote.
		{"work from anywhere qualified after", "Flexible PTO and the freedom to work from anywhere " +
			"in the world for up to a month — because life doesn't pause, and neither should you.", ""},
		{"work from anywhere qualified before", "Our benefits include competitive compensation and " +
			"flexible working arrangements, allowing you to work from anywhere for up to 45 days per year.", ""},
		{"qualified phrase does not block unrelated remote phrase", "Our benefits include the freedom " +
			"to work from anywhere for up to a month. Otherwise, this is a fully remote position open to anyone.", "remote"},
		{"unrelated up to near 100 percent remote unaffected", "This is a 100% remote role, with a " +
			"signing bonus of up to $2,000.", "remote"},
		{"scan continues past a qualified repeat to an unqualified one", "Benefits include up to 12 " +
			"days work from anywhere per year. Separately, you can work from anywhere in the EU on a " +
			"permanent basis.", "remote"},

		// Allowance-noun guard — real prod sentences where the phrase COUNTS days of a perk
		// rather than stating the arrangement. Both postings are hybrid on their own ATS
		// (Workable workplace "hybrid", Teamtailor remoteStatus "hybrid"), and both were served
		// as remote off these lines (job_reports, 2026-10).
		{"work-from-anywhere days perk", "<li>25 days holiday + bank holidays</li><li>45 " +
			"work-from-anywhere days: giving you the flexibility to work your way.</li>", ""},
		{"work-from-home day perk", "Take your birthday off, wrap up two hours earlier on Fridays, " +
			"and enjoy one work-from-home day each week—plus 20 extra remote days from anywhere in the world.", ""},
		{"work from home weeks perk", "Two work from home weeks a year on top of your holiday.", ""},
		{"em dash right after the counted days", "45 work-from-home days—giving you the flexibility to work your way.", ""},
		{"allowance guard does not block a plain statement", "Enjoy 10 work-from-anywhere days. " +
			"Otherwise this is a work from home position.", "remote"},
		{"work from home day-to-day is not an allowance", "You will work from home day-to-day " +
			"with occasional client visits.", "remote"},

		// Trap negatives — incidental tokens that must NOT trigger a match.
		{"distributed systems", "Experience building distributed systems at scale.", ""},
		{"hybrid cloud", "You will manage our hybrid cloud infrastructure.", ""},
		{"remote server", "Debug issues on a remote server over SSH.", ""},
		{"remote team", "Collaborate with a remote team across time zones.", ""},
		// A remote phrase qualifying TEAMS in the plural describes teams in general — the
		// candidate's past, the people they will work with — not this posting. Verbatim
		// from a prod "Senior Product Designer - Barcelona Hybrid" served as remote.
		{"fully remote teams", "<li>Experience working with distributed or fully remote teams</li>", ""},
		{"remote-first teams", "You have led remote-first teams before.", ""},
		{"a fully remote team is a statement", "We are a fully remote team spread across Europe.", "remote"},
		{"remote teams guard does not block a later statement", "Experience with fully remote " +
			"teams. This is a fully remote position.", "remote"},
		{"bare in office", "Free snacks in office and a great culture.", ""},
		{"incidental from our office", "Enjoy free lunch from our office cafeteria.", ""},
		{"no arrangement phrase", "We build payments infrastructure in Go.", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WorkModeFromDescription(tt.desc); got != tt.want {
				t.Errorf("WorkModeFromDescription(%q) = %q, want %q", tt.desc, got, tt.want)
			}
		})
	}
}

// TestRemoteContradicted covers the denial dictionary. Every "does not fire" case below is
// a sentence taken from a real prod posting the catalogue serves as remote, not an invented
// one — see the change's design.md for the sample the list was measured against.
func TestRemoteContradicted(t *testing.T) {
	tests := []struct {
		name string
		desc string
		want bool
	}{
		// The reported posting (freehire#2555): NVIDIA JR2020330 states both denials.
		{"nvidia on-site", "This position is 100% on-site based at either our Dallas or Houston " +
			"Contract Manufacturing (CM) facility.", true},
		{"nvidia no arrangement", "Candidates must be able to work full-time on-site at one of " +
			"these locations (this role does not offer remote or hybrid arrangements).", true},

		// The denial families, as employers actually write them.
		{"not a remote position", "This is not a remote position. Essential functions:", true},
		{"not a remote role", "FTC & perm opportunities. This is not a remote role.", true},
		{"not a remote job", "This is not a remote job and candidate has to be in Chennai office daily.", true},
		{"dash form", "Executive Assistant to the General Manager (Mentor, OH) onsite – not a remote position", true},
		{"bare 100% onsite", "Lancaster, Ohio • Full-time • 100% onsite. Recommended salary range:", true},
		{"no remote work", "No remote work is possible for this role.", true},
		{"remote work not available", "Remote work is not available for this team.", true},

		// Markup must not decide the answer: an editor's <strong> inside the phrase, and an
		// &nbsp; between its words, are both real and both meaningless.
		{"phrase split by a tag", "This is not a <strong>REMOTE POSITION</strong>.", true},
		{"phrase split by an entity", "This is&nbsp;not a remote position.", true},

		// A denial scoped to a trial period or a follow-on role is not a denial about THIS
		// posting's arrangement. Both sentences are verbatim from prod.
		{"trial period", "Work location status: fully on-site for the first 90 days at the " +
			"Edwardsville, IL headquarters. After successful completion of training you may work remotely.", false},
		{"trial period, 100%", "The role is 100% on-site for the first 30-90 days at headquarters.", false},
		{"follow-on role", "Intern must be willing to live/work in the Washington, DC region. " +
			"This is not a remote job if hired afterward.", false},

		// Trap negatives — phrases deliberately left OUT of the dictionary because prose
		// qualifies them routinely, plus the incidental tokens the gap-filling list already guards.
		{"parking on-site only", "Free parking on-site only for badged employees.", false},
		{"must be onsite occasionally", "You must be onsite for quarterly planning weeks.", false},
		{"fully on-site alone", "The team is fully on-site in Berlin.", false},
		{"remote team", "Collaborate with a remote team across time zones.", false},
		{"hybrid cloud", "You will manage our hybrid cloud infrastructure.", false},
		{"genuinely remote", "This is a fully remote position open to anyone in the EU.", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RemoteContradicted(tt.desc); got != tt.want {
				t.Errorf("RemoteContradicted(%q) = %v, want %v", tt.desc, got, tt.want)
			}
		})
	}
}

// TestRemoteContradictedReadsPastAQualifiedDenial guards the scan itself rather than the
// dictionary: a posting that qualifies one denial and then states another unqualified one is
// still denying remote work, so stopping at the first qualified match would be wrong.
func TestRemoteContradictedReadsPastAQualifiedDenial(t *testing.T) {
	desc := "This is not a remote position if hired afterward. " +
		"To be clear: this is not a remote position."
	if !RemoteContradicted(desc) {
		t.Error("RemoteContradicted stopped at the qualified match instead of scanning on")
	}
}

func TestWorkModeFromDescriptionHomeWorkingOptionsAndWeekLimit(t *testing.T) {
	for _, tc := range []struct{ desc, want string }{
		{"Flexible work from home options available.", ""},
		{"Benefits: Work From Home Opportunities + we'll pay for any equipment you need.", ""},
		{"Benefits include a work-from-home stipend and flexible hours.", ""},
		{"Benefits: Work From Home Opportunity", ""},
		{"This is a work from home opportunity. You must be onsite for quarterly planning.", "remote"},
		{"This position is a work-from-home opportunity.", "remote"},
		{"This is a great 100% work from home opportunity.", "remote"},
		{"This role is an exciting work-from-home opportunity.", "remote"},
		{"We offer work from home options for employees.", ""},
		{"This is an on-site role. Benefits include work-from-home flexibility.", "onsite"},
		// freehire#5272: the home working is bounded in time, so it is a perk, not the arrangement.
		{"Full-Time Onsite - Monday to Friday. Flexibility to work from home during holiday periods.", "onsite"},
		{"Flexibility to work from home during holiday periods.", ""},
		{"Flexibility to work from home during the school holidays.", ""},
		{"You may work from home occasionally.", ""},
		{"You may work from home when needed.", ""},
		{"You may work from home on Fridays.", ""},
		// A weekday that opens a range is the whole working week: the arrangement, not a perk.
		{"You will work from home on weekdays.", "remote"},
		{"You will work from home on Monday through Friday.", "remote"},
		{"You will work from home Monday to Friday.", "remote"},
		{"You will work from home Mon-Fri.", "remote"},
		// Unbounded home working still states the arrangement.
		{"You will work from home during the week.", "remote"},
		{"You may work from home during your first week.", "remote"},
		{"We offer work from home opportunities. In this role, you will work from home every day.", "remote"},
		{"Flex Week: Work from home up to 2 days/week (depending on your team's needs)", ""},
		{"Work from home up to 3 days/week", ""},
		{"Work-from-home up to three days per week", ""},
		{"Work from home up to 1 day a week", ""},
		{"Work from home up to 4 days/week. Separately, this is a fully remote position.", "remote"},
		{"This is a work from home position.", "remote"},
	} {
		if got := WorkModeFromDescription(tc.desc); got != tc.want {
			t.Errorf("WorkModeFromDescription(%q) = %q, want %q", tc.desc, got, tc.want)
		}
	}
}
