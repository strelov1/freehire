package atsapply

import (
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// Every wording is from a real form (2026-12-26).
func TestReadWorkAuthQuestion(t *testing.T) {
	cases := map[workAuthAsk][]string{
		asksAuthorized: {
			"Are you legally authorized to work in the United States?",
			"Do you have a valid work permit for Germany?",
			"If hired, can you show proof of authorization to work in the United States?",
			"WORK AUTHORIZATION QUESTION 1: Are you legally permitted to work in the USA?",
			"Are you authorized to work in the United States (with or without sponsorship)?",
			"Are you legally authorized to work in the U.S.? Please note Ardent does not sponsor for employment.",
			"Are you a US Citizen or lawfully authorized to work in the U.S.?",
			"U.S. WORK AUTHORIZATION",
			"Are you legally allowed to work in the United States?",
			"Do you have the right to live and work in the UK?",
			"Are you currently legally authorized to work in the country in which this job is based (e.g. you are a citizen, you have a visa, etc.)?",
			"For Snowflake to anticipate possible immigration timelines and obligations, could you confirm you are currently authorized to work in the country to which you are applying?",
			"Are you authorized to work lawfully in the United States for Cirque du Soleil Entertainment Group?",
			"Have you the necessary legal permissions to work?",
			"Are you legally authorized to work in the United States?Please answer Yes or No.",
		},
		asksSponsorship: {
			"Will you now or in the future require sponsorship for employment visa status (e.g. H-1B visa status)?",
			"At this time, we are unable to provide visa sponsorship. Will you now or in the future require sponsorship to work in the United States?",
			"Do you require a visa to work for the EU?",
			"Employer Sponsorship",
			"GILLIG does not sponsor employment visas. Will you ever have to be sponsored for an employment visa status?",
			"Will you now or in the future require authorization to work in the United States?",
			"Do you require permission to work in the UK?",
			"Will you need employer support (such as visa sponsorship) now or in the future to work in this role?",
			"Will you now or in the future require N26 to commence an immigration case in order to employ you?",
			"If you're not a US citizen, will you require sponsorship?",
			"Do you now, and will you in the future, require sponsorship to work in the United States?",
		},
		asksUnsponsored: {
			"Are you authorized to work in the United States without sponsorship?",
			"Are you legally authorized to work in the United States for any employer?",
			"Do you have the unrestricted right to work in the United States?",
			"Do you currently have the full right to work in the UK without requiring visa sponsorship now or in the future?",
			"Will you be able to work for Kyo in the United States, now and in the future, without Kyo sponsoring an employment-based visa?",
			"Please confirm that you have the right to work in the UK without visa sponsorship",
			"Are you legally eligible to work for any company within the US? If no, please explain.",
		},
		asksSomethingElse: {
			"Have you ever been excluded, suspended, or otherwise deemed ineligible to participate in any state or federal healthcare program (including Medicare or Medicaid)?",
			"Are you Board Certified or Board Eligible?",
			"I authorize Lead For America and the American Connection Corps to conduct a criminal background check on my behalf.",
			"Are you legally authorized to work in the country you reside?",
			"Are you legally authorized to work in the United States, and will you require employment visa sponsorship now or in the future?",
			"Are you Legally Authorized to work in the United States of America and over the age of 18?",
			"Are you legally authorized to work in the US as a US citizen or Fully Naturalized US Citizen?",
			"Is your current work authorization dependent upon your spouse’s immigration related sponsorship status?",
			"Are you currently in student (F-1) or Trainee (J1) status and/or have work authorization under CPT, OPT or STEM OPT?",
			"Do you currently reside in Canada? Are you eligible to work in Canada?",
			// A visa held now is not the same as a sponsorship needed.
			"Are you legally authorised to work permanently in the UK? (without a visa or sponsorship)",
			"Are you legally allowed to work in the United States, without work authorization?",
			// The words of a right to work, about something else.
			"Do you agree to allow Aker Systems to store and process your data for the purpose of considering your eligibility for employment?",
			"Are you eligible to work in Department of Defense (DoD) Impact Level 4 or above cloud service environments?",
			"If you hold a work visa, please advise the expiry date, any conditions or any other relevant information",
			"Could your legal entitlement to work in this location change at any point?",
			"Are you currently in Riyadh and eligible to work in KSA?",
			"ARE YOU AUTHORIZED TO WORK IN THE US AND HOLD A CLEARANCE?",
			"Are you authorized to work in the US with TS/SCI Clearance?",
			"Are you a US citizen and will you require sponsorship?",
			"Will you require sponsorship, and Are you authorized to work in the US?",
			"Will you require sponsorship and are you a US citizen?",
			"Are you currently located in Singapore and do you require sponsorship",
			"Are you currently in Singapore and do you require sponsorship?",
			"Do you have a valid work permit to work in UK currently and will you need sponsorship in the future?",
			"Are you authorized to work in a country other than the United States?",
			"Please confirm that you are not authorized to work in the US without sponsorship",
			// What follows the question turns it, or tells those on a visa how to answer.
			"Are you authorized to work in the US without sponsorship? Answer No if you are on any visa.",
			"Will you now or in the future require Appian to sponsor you? (Please note that if you are in F-1 OPT/STEM OPT, H-4 EAD, etc. you must answer YES to this question).",
			"Do you have the right to work in the UK? Without requiring sponsorship",
			"Are you authorized to work in the US? Answer No if you require employer sponsorship.",
			"Are you legally authorized to work in the country in which this position is posted? (Answer Yes if you are a citizen. Answer No if you are on any visa.)",
			// A region is no country, and no list of its countries is kept.
			"Are you authorized to work in North America?",
			"Do you have a European work permit?",
			"",
		},
	}
	for want, labels := range cases {
		for _, label := range labels {
			if got, _ := readWorkAuthQuestion(label); got != want {
				t.Errorf("%q reads as %d, want %d", label, got, want)
			}
		}
	}
}

func TestResolve_WorkAuthorizationOfTheCountryAskedAbout(t *testing.T) {
	const (
		inUS        = "Are you legally authorized to work in the United States?"
		inUK        = "Do you have the right to work in the UK?"
		inEU        = "Are you eligible to work in the EU?"
		inEither    = "Are you legally authorized to work in Canada or USA?"
		here        = "Are you authorized to work in the country where this job is located?"
		unsponsored = "Are you authorized to work in the U.S. without sponsorship?"
		visaUS      = "Do you require a visa to work for the US?"
		sponsorUS   = "Will you now or in the future require sponsorship to work in the United States?"
		oneVisa     = "If you do/would require immigration support, would you need an H1B, O1 visa, or transfer of either?"
		anyVisa     = "Will you immediately require EQT to sponsor you for an employment visa, such as an H-1B?"
		inBoth      = "Are you legally allowed to work in both the US and Canada?"
		usMobileCA  = "Are you authorized to work lawfully in Canada for US Mobile Inc?"
		usMobileUS  = "Are you authorized to work lawfully in the US for US Mobile Inc?"
		inEach      = "Are you authorized to work in the US, Canada and Mexico?"
		inOneOf     = "Are you authorized to work in the US, Canada or Mexico?"
		atAirport   = "Are you authorized to work from Hong Kong International Airport?"
		inTown      = "Are you authorized to work in Lebanon, Pennsylvania?"
		inTownAndDE = "Are you authorized to work in Lebanon, Pennsylvania and Germany?"
		withSlash   = "Are you legally authorized to work in the United States/Canada?"
		inEUAndMore = "Are you authorized to work in the EU, US and Canada?"
		inEUAndUK   = "Are you authorized to work in the EU and the UK?"
		policyFirst = "We are an equal opportunity employer. Are you authorized to work in the US without visa sponsorship?"
	)
	cases := []struct {
		label, posting, list, needs string
		want                        string // "1" yes, "0" no, "" parked
	}{
		// The posting is in both countries, the question is about one of them.
		{inUS, "gb,us", "GB", "", "0"},
		{inUK, "gb,us", "GB", "", "1"},
		{here, "gb,us", "GB", "", "1"},
		// The question names a country the posting is not in, or the posting's is unknown.
		{inUS, "gb", "GB", "", "0"},
		{inUS, "gb", "US", "", "1"},
		{inUK, "", "GB", "", "1"},
		{inUK, "", "US", "", "0"},
		{inUK, "", "", "", ""},
		{inEU, "de", "DE", "", "1"},
		{inEU, "de", "US", "", "0"},
		// Neither the posting's country nor a plain "no": the EU is more than Germany.
		{inEU, "de", "FR", "", ""},
		{inEither, "ca", "US", "", ""},
		{inEither, "ca", "BR", "", "0"},
		{inBoth, "us", "US", "", ""},
		{inBoth, "us", "US,CA", "", "1"},
		{inBoth, "us", "BR", "", "0"},
		{inEach, "us", "US,MX", "", ""},
		{inEach, "us", "US,CA,MX", "", "1"},
		{inOneOf, "us", "US,MX", "", "1"},
		{withSlash, "us", "US", "", "1"},
		{inEUAndMore, "de", "DE,CA", "", ""},
		{inEUAndUK, "de", "DE", "", ""},
		{inEUAndUK, "de", "DE,GB", "", "1"},
		// A country in the employer's name is not the one asked about.
		{usMobileCA, "us", "US", "", "0"},
		{usMobileUS, "us", "US", "", "1"},
		{atAirport, "us", "US", "", "0"},
		{inTown, "us", "US", "", "1"},
		{inTownAndDE, "de", "DE", "", ""},
		{inTownAndDE, "de", "US,DE", "", "1"},
		// Puerto Rico is a part of the United States.
		{here, "pr", "US", "", "1"},

		{unsponsored, "us", "US", "no", "1"},
		{unsponsored, "us", "US", "yes", ""},
		{unsponsored, "us", "US", "", ""},
		{unsponsored, "us", "BR", "yes", "0"},
		{unsponsored, "us", "", "no", ""},

		// "I need no visa" was said about the countries on the list.
		{visaUS, "gb", "GB", "no", ""},
		{visaUS, "gb", "GB,US", "no", "0"},
		{visaUS, "gb", "GB", "yes", "1"},
		{visaUS, "gb", "", "no", "0"},
		{visaUS, "us", "GB", "no", ""},
		{sponsorUS, "gb,us", "GB", "no", ""},
		// The posting's own country: the answer as the candidate stated it.
		{sponsorUS, "us", "BR", "no", "0"},

		{oneVisa, "us", "US", "no", "0"},
		{oneVisa, "us", "US", "yes", ""},
		{anyVisa, "us", "US", "yes", "1"},

		{policyFirst, "us", "US", "no", "1"},
	}
	for _, tc := range cases {
		answers := map[string]string{"authorized_countries": tc.list, "visa_sponsorship_needed": tc.needs}
		plan := Resolve([]MergedField{yesNoField(tc.label)}, answers, false, Facts{JobCountries: strings.FieldsFunc(tc.posting, func(r rune) bool { return r == ',' })})
		got := ""
		if len(plan.Fields) == 1 {
			got = plan.Fields[0].Value
		}
		if got != tc.want {
			t.Errorf("%q, posting in %q, may work in %q, needs sponsorship %q: answered %q, want %q", tc.label, tc.posting, tc.list, tc.needs, got, tc.want)
		}
	}
}

// An optional question is not parked, so the one answer the label rules know must not reach the
// opposite question.
func TestResolve_OptionalSponsorshipQuestion(t *testing.T) {
	answers := map[string]string{"authorized_countries": "US", "visa_sponsorship_needed": "no"}
	for label, want := range map[string]string{
		"Will you now or in the future require visa sponsorship?":                                               "0",
		"Are you currently authorized to work in the United States without current or future visa sponsorship?": "",
		"We are an equal opportunity employer. Are you authorized to work in the US without visa sponsorship?":  "",
	} {
		field := yesNoField(label)
		field.Required = false
		plan := Resolve([]MergedField{field}, answers, false, Facts{JobCountries: []string{"us"}})
		got := ""
		if len(plan.Fields) == 1 {
			got = plan.Fields[0].Value
		}
		if got != want || len(plan.Unmapped) != 0 {
			t.Errorf("%q: answered %q, want %q; parked %v", label, got, want, plan.Unmapped)
		}
	}
}

// The statement that is picked must hold as a whole. The one that is not picked claims nothing.
func TestResolve_SponsorshipStatement(t *testing.T) {
	const (
		require     = "Do you require visa sponsorship?"
		needsVisa   = "Yes - I require sponsorship or currently am on a visa."
		citizen     = "No - I am a US citizen or permanent resident. I do not require Visa sponsorship to work in the US."
		authorized  = "No - I am authorized to work in the US and do not require sponsorship."
		permanent   = "Are you legally authorized to work in the United States on a permanent basis without requiring employer visa sponsorship now or at any point in the future?"
		permanently = "Yes — I am permanently authorized to work in the U.S. without sponsorship now or in the future."
		willRequire = "No — I currently require or will require employer visa sponsorship now or in the future."
		status      = "Would you, now or in the future, require immigration sponsorship for work authorization?"
		notWithout  = "Yes – I am not currently authorized to work in the U.S. without sponsorship, or I will need sponsorship in the future."
		fullRight   = "No, I have full right to work in the US"
		noRight     = "Yes, I do not have the right to work in the US without sponsorship"
		rightAndNo  = "I am legally authorized to work in the US and require employer sponsorship."
		national    = "I am a national of the United States with full right to work"
		canAndNeed  = "I can legally work in the US, but require sponsorship"
	)
	for _, tc := range []struct{ label, first, second, list, needs, want string }{
		{require, needsVisa, citizen, "US", "no", ""},
		{require, needsVisa, citizen, "US", "yes", needsVisa},
		{require, needsVisa, authorized, "US", "no", authorized},
		{require, needsVisa, authorized, "BR", "no", ""},
		{require, needsVisa, authorized, "BR", "yes", needsVisa},
		// The "Yes" and "No" they begin with answer the label, not the need.
		{permanent, permanently, willRequire, "US", "no", permanently},
		{permanent, permanently, willRequire, "BR", "yes", willRequire},
		{status, notWithout, authorized, "US", "no", authorized},
		{status, notWithout, authorized, "BR", "yes", notWithout},
		{require, noRight, fullRight, "US", "no", fullRight},
		{require, noRight, fullRight, "BR", "yes", noRight},
		{require, rightAndNo, authorized, "BR", "yes", ""},
		{require, rightAndNo, authorized, "US", "yes", rightAndNo},
		{require, needsVisa, national, "US", "no", ""},
		{require, canAndNeed, authorized, "BR", "yes", ""},
		{require, canAndNeed, authorized, "US", "yes", canAndNeed},
	} {
		field := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true, Options: []applyform.Option{
			{Label: tc.first, Value: tc.first}, {Label: tc.second, Value: tc.second},
		}}
		answers := map[string]string{"authorized_countries": tc.list, "visa_sponsorship_needed": tc.needs}
		plan := Resolve([]MergedField{field}, answers, false, Facts{JobCountries: []string{"us"}})
		got := ""
		if len(plan.Fields) == 1 {
			got = plan.Fields[0].Value
		}
		if got != tc.want {
			t.Errorf("%q, may work in %q, needs sponsorship %q: picked %q, want %q", tc.label, tc.list, tc.needs, got, tc.want)
		}
	}
}
