package atsapply

import (
	"slices"
	"strings"
)

// workAuthTerms name a question about the candidate's right to work: authorization,
// eligibility, a permit, right to work, a visa or sponsorship.
var workAuthTerms = []string{
	"authoriz", "authoris", "eligib", "work permit", "permit to work", "right to work",
	"work visa", "visa", "sponsor", "employment eligibility", "legally entitled to work",
}

// authorizationTerms are the authorization wording alone, without the visa and sponsorship
// words that every option of a sponsorship pair carries.
var authorizationTerms = []string{
	"authoriz", "authoris", "eligib", "work permit", "permit to work", "right to work",
	"employment eligibility", "legally entitled to work",
}

// needTerms are the asking verbs: "do you NEED / REQUIRE / will you NEED sponsorship".
var needTerms = []string{"need", "require", "requir", "will you", "now or in the future", "in future", "seek", "want"}

// asksSponsorship reports whether a question asks whether the candidate NEEDS sponsorship or
// a work visa / permit — as opposed to whether they already HOLD one, which is an
// authorization question (a candidate who needs no sponsorship must not be declared to hold
// no permit). The word "visa" or "work permit" alone does not make it one: a requirement is
// asked for, or it is not.
func asksSponsorship(label string) bool {
	return containsAnyTerm(label, []string{"sponsor"}) ||
		(containsAnyTerm(label, []string{"visa", "work permit"}) && containsAnyTerm(label, needTerms))
}

// plainYesNo returns the values of a plain Yes and No pair, when the field offers exactly
// those two options. A third option ("Unsure", "Other") means the answer would need a
// judgement this cannot make, and the question parks.
func plainYesNo(f MergedField) (yes, no string, ok bool) {
	if len(f.Options) != 2 {
		return "", "", false
	}
	for _, opt := range f.Options {
		switch foldOption(opt.Label) {
		case "yes":
			yes = opt.Value
		case "no":
			no = opt.Value
		default:
			return "", "", false
		}
	}
	return yes, no, yes != "" && no != ""
}

// resolveWorkAuth answers a choice about the candidate's right to work from structured facts
// only:
//
//   - "Do you need sponsorship / a visa?" — the candidate's own visa_sponsorship_needed: a
//     plain Yes/No pair takes its values, and so does a pair of STATEMENTS about sponsorship
//     ("I require employer sponsorship" / "... and do not require sponsorship"), where the
//     negated one is "No".
//   - "Are you authorized to work in [country]?" — authorized_countries, the complete list the
//     candidate stated, against the posting's countries (Facts): Yes when the posting has one
//     on the list, No when it has none. The posting's countries must be known: "not on the
//     list" is the candidate's own statement only against a known country, never a guess.
//
// A missing fact parks. No model is ever shown these questions (draftable).
func resolveWorkAuth(f MergedField, answers map[string]string, facts Facts) (ResolvedField, bool) {
	if !f.Required || !isWorkAuthLabel(f.Label) {
		return ResolvedField{}, false
	}
	yes, no, ok := plainYesNo(f)
	// The options can name sponsorship where the question does not ("What is your current work
	// authorization status in Canada? | I require employer sponsorship | ... do not").
	sponsorship := asksSponsorship(f.Label)
	if !ok {
		yes, no, ok = sponsorshipStatements(f)
		sponsorship = ok
	}
	if ok && sponsorship && statementsAssertAuthorization(f) && !authorizedForPosting(answers, facts) {
		// "I am legally authorized to work in Canada and do not require sponsorship": the
		// sponsorship fact alone does not establish the Canadian authorization, so the pair is
		// not mapped unless that claim holds on its own.
		ok = false
	}
	if !ok {
		return ResolvedField{}, false
	}
	fill := func(value string) (ResolvedField, bool) {
		return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true
	}
	if sponsorship {
		switch strings.ToLower(strings.TrimSpace(answers["visa_sponsorship_needed"])) {
		case "yes":
			return fill(yes)
		case "no":
			return fill(no)
		}
		return ResolvedField{}, false
	}
	authorized := authorizedSet(answers["authorized_countries"])
	if len(authorized) == 0 || len(facts.JobCountries) == 0 {
		return ResolvedField{}, false
	}
	if slices.ContainsFunc(facts.JobCountries, func(c string) bool { return authorized[strings.ToLower(c)] }) {
		return fill(yes)
	}
	return fill(no)
}

// sponsorshipStatements reads a pair of options that state whether the candidate needs
// sponsorship: the one carrying a negation is "No", the other "Yes". Both must mention
// sponsorship and differ on it, so two options that both require it, or neither, map to
// nothing.
func sponsorshipStatements(f MergedField) (yes, no string, ok bool) {
	if len(f.Options) != 2 {
		return "", "", false
	}
	var positive, negative string
	for _, opt := range f.Options {
		switch {
		case !asksSponsorship(opt.Label):
			return "", "", false
		case isNegative(opt.Label):
			negative = opt.Value
		default:
			positive = opt.Value
		}
	}
	return positive, negative, positive != "" && negative != ""
}

// statementsAssertAuthorization reports whether a statement option also claims the right to
// work ("I am legally authorized to work in Canada and do not require sponsorship"). Only
// the authorization wording counts: every option of a sponsorship pair mentions sponsorship.
func statementsAssertAuthorization(f MergedField) bool {
	for _, opt := range f.Options {
		if containsAnyTerm(opt.Label, authorizationTerms) {
			return true
		}
	}
	return false
}

// authorizedForPosting reports whether authorized_countries covers one of the posting's
// countries. Unknown posting countries do not count: nothing is established against them.
func authorizedForPosting(answers map[string]string, facts Facts) bool {
	authorized := authorizedSet(answers["authorized_countries"])
	for _, country := range facts.JobCountries {
		if authorized[strings.ToLower(country)] {
			return true
		}
	}
	return false
}

// authorizedSet parses the authorized_countries answer ("US, BR") into a lookup set.
func authorizedSet(answer string) map[string]bool {
	set := map[string]bool{}
	for code := range strings.SplitSeq(answer, ",") {
		if code = strings.TrimSpace(code); code != "" {
			set[strings.ToLower(code)] = true
		}
	}
	return set
}
