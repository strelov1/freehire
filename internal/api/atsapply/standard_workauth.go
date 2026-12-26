package atsapply

import (
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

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

// resolveWorkAuth answers a choice about the candidate's right to work from what they stated: a
// plain Yes/No pair by what the label asks (workAuthAnswer), a pair of statements about sponsorship
// by the one that holds (sponsorshipStatement). No model is ever shown these questions (draftable).
func resolveWorkAuth(f MergedField, answers map[string]string, facts Facts) (ResolvedField, bool) {
	if !f.Required || !isWorkAuthLabel(f.Label) {
		return ResolvedField{}, false
	}
	ask, sentence := readWorkAuthQuestion(f.Label)
	var value string
	if yes, no, ok := plainYesNo(f); ok {
		value = map[string]string{"yes": yes, "no": no}[workAuthAnswer(ask, sentence, answers, facts)]
	} else {
		value = sponsorshipStatement(f, ask, answers, facts)
	}
	if value == "" {
		return ResolvedField{}, false
	}
	return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true
}

// workAuthAnswer returns "yes" or "no" for an ask, or "" when the candidate's stated facts do not
// give the answer. The facts are authorized_countries, the complete list of where they may work,
// and visa_sponsorship_needed:
//
//   - asksAuthorized: whether the list has one of the countries asked about.
//   - asksUnsponsored: the same, and "yes" also takes a "no" to needing sponsorship. A candidate who
//     may work there and needs sponsorship may need it there later, or only elsewhere.
//   - asksSponsorship: visa_sponsorship_needed, as stated. A "no" is not carried to a country that
//     the list does not have when the question singles it out, or asks about the visa or the permit
//     itself. A "yes" is not carried to one type of visa.
func workAuthAnswer(ask workAuthAsk, sentence string, answers map[string]string, facts Facts) string {
	named := countriesNamedBy(sentence)
	asked := countriesAsked(named, facts.JobCountries)
	authorized := authorizedSet(answers["authorized_countries"])
	onList := func(country string) bool { return authorized[strings.ToLower(country)] }
	listed := slices.ContainsFunc(asked, onList)
	// "No" takes both sides known, and no other country of the question on the list: "in the US or
	// Canada?" on a posting in the US is not a "no" from a candidate who may work in Canada.
	notListed := len(authorized) > 0 && len(asked) > 0 && !listed && !slices.ContainsFunc(named, onList)
	// "In the US, Canada or Mexico" takes one of them, "in the US, Canada and Mexico" takes each.
	between := andWord
	if !orWord.MatchString(sentence) {
		between = andOrComma
	}
	everywhere := !slices.ContainsFunc(between.Split(sentence, -1), func(part string) bool {
		// The "Lebanon" of "in Lebanon, Pennsylvania" is not a country of the sentence.
		countries := slices.DeleteFunc(countriesNamedBy(part), func(country string) bool { return !slices.Contains(named, country) })
		return len(countries) > 0 && !slices.ContainsFunc(countries, onList)
	})
	needs := statedSponsorship(answers)
	switch ask {
	case asksSomethingElse:
	case asksAuthorized, asksUnsponsored:
		if notListed {
			return "no"
		}
		if listed && everywhere && (ask == asksAuthorized || needs == "no") {
			return "yes"
		}
	case asksSponsorship:
		noHolds := !notListed || employerSupport.MatchString(sentence) && slices.Equal(asked, facts.JobCountries)
		yesHolds := !visaType.MatchString(sentence) || asExample.MatchString(sentence)
		if needs == "no" && noHolds || needs == "yes" && yesHolds {
			return needs
		}
	}
	return ""
}

var (
	andWord    = regexp.MustCompile(`(?i)\s(?:and|&)\s`)
	andOrComma = regexp.MustCompile(`(?i)\s(?:and|&)\s|,`)
	// Whether an employer has to sponsor them is for the candidate to say. Whether they need a visa or a
	// permit at all follows from their list of countries too.
	employerSupport = regexp.MustCompile(`(?i)\b(?:sponsor|support|assist|help|petition|immigration case)`)
	// "Would you need an H1B or an O1 visa?" asks which one. "A visa such as an H-1B" does not.
	visaType  = regexp.MustCompile(`(?i)\b(?:h-?1-?b1?|o-?1|l-?1|e-?3|tn|opt|cpt)\b`)
	asExample = regexp.MustCompile(`(?i)\b(?:such as|like|includes?|including|instance|example|ie|eg|etc|other|similar)\b`)
)

// statedSponsorship returns the candidate's "yes" or "no" to needing sponsorship, "" when unstated.
func statedSponsorship(answers map[string]string) string {
	return strings.ToLower(strings.TrimSpace(answers["visa_sponsorship_needed"]))
}

// sponsorshipAnswers reports whether visa_sponsorship_needed is the answer to a question as it
// stands, so that a text field may take the word: not to "Are you authorized to work here without
// visa sponsorship?", which the same candidate answers the other way round.
func sponsorshipAnswers(label string, answers map[string]string, facts Facts) bool {
	ask, sentence := readWorkAuthQuestion(label)
	return ask == asksSponsorship && workAuthAnswer(ask, sentence, answers, facts) != ""
}

// employerName is two capitals or more after a word that leads to an employer: "for US Mobile Inc".
var employerName = regexp.MustCompile(`\b(?:for|at|by|with)(?: \p{Lu}[\pL\d&'’-]*){2,}`)

// countriesNamedBy returns the countries a question names, without the one in an employer's name:
// "authorized to work in Canada for US Mobile Inc" is about Canada.
func countriesNamedBy(sentence string) []string {
	named, _ := location.CountriesNamedIn(employerName.ReplaceAllStringFunc(sentence, func(name string) string {
		_, words := location.CountriesNamedIn(name)
		if slices.ContainsFunc(words, func(word string) bool { return !isKnownWord(word, workAuthWords, supportWords) }) {
			return ""
		}
		return name
	}))
	return named
}

// countriesAsked returns the countries a question that names these is about: the posting's own, or
// those of them it names. One that names only other countries is about those ("... in the US?" on
// every form of an employer that also hires in Britain).
func countriesAsked(named, posting []string) []string {
	if len(named) == 0 {
		return posting
	}
	own := slices.DeleteFunc(slices.Clone(posting), func(country string) bool {
		return !slices.Contains(named, strings.ToLower(country))
	})
	if len(own) == 0 {
		return named
	}
	return own
}

var (
	leadingYesNo = regexp.MustCompile(`(?i)^\W*(?:yes|no)\b\W*`)
	// "No, I am not authorized to work in the US without sponsorship" says that it is needed.
	deniesRight = regexp.MustCompile(`(?i)(?:\bnot|n['’]t) (?:\w+ ){0,3}?(?:authori[sz]ed|eligible|entitled|permitted|allowed|able|have|hold|possess)\b`)
	claimsRight = regexp.MustCompile(`(?i)\bi(?: am|['’]m| have| hold)\b (?:\w+ ){0,3}?(?:authori[sz]|eligib|entitle|permi|allowed|right)` +
		`|^\W*(?:(?:yes|no)\b\W*)?i can (?:(?:legally|lawfully|currently|now) ){0,2}work\b`)
	statesRight = regexp.MustCompile(`(?i)\b(?:authori[sz]|eligib|entitle|permit|allowed|right|legal|lawful|can work|able to work)`)
)

// sponsorshipStatement picks between two options that state whether the candidate needs sponsorship
// ("I require employer sponsorship" / "I am authorized to work in Canada and do not require
// sponsorship") and returns its value, or "" when neither holds as a whole. A right to work, stated
// by the option or asked about by the label, takes the list of countries as well: the sponsorship
// fact does not establish it. No stated fact establishes a citizenship.
func sponsorshipStatement(f MergedField, ask workAuthAsk, answers map[string]string, facts Facts) string {
	needs := statedSponsorship(answers)
	if len(f.Options) != 2 || needs != "yes" && needs != "no" {
		return ""
	}
	first, second := statedNeed(f.Options[0].Label), statedNeed(f.Options[1].Label)
	if first == "" || second == "" || first == second {
		return ""
	}
	picked := f.Options[0]
	if second == needs {
		picked = f.Options[1]
	}
	text := plainText(picked.Label)
	if citizenship.MatchString(text) || len(unknownWords(text, workAuthWords, supportWords)) > 0 {
		return ""
	}
	aboutRight := ask == asksAuthorized || ask == asksUnsponsored
	if needs == "no" {
		aboutRight = aboutRight || ask == asksSomethingElse || statesRight.MatchString(text)
	}
	whole := plainText(f.Label) + " " + text
	// "I am authorized to work in the US and require sponsorship" states both.
	if needs == "yes" && claimsRight.MatchString(text) && !deniesRight.MatchString(text) && workAuthAnswer(asksAuthorized, whole, answers, facts) != "yes" {
		return ""
	}
	if aboutRight && workAuthAnswer(asksUnsponsored, whole, answers, facts) == map[string]string{"yes": "no", "no": "yes"}[needs] ||
		!aboutRight && workAuthAnswer(asksSponsorship, whole, answers, facts) == needs {
		return picked.Value
	}
	return ""
}

// statedNeed reads an option that speaks of sponsorship: "yes" when it says that the candidate needs
// it, "no" when it says that they do not, "" when it says neither. The "Yes" or "No" an option begins
// with answers the label, whichever way that asks.
func statedNeed(option string) string {
	text := leadingYesNo.ReplaceAllString(plainText(option), "")
	if at := withoutSupport.FindStringIndex(text); at != nil && !deniesRight.MatchString(text[:at[0]]) {
		return "no"
	} else if at != nil || needsSupport.MatchString(text) {
		return "yes"
	}
	return ""
}

// authorizedSet parses the authorized_countries answer ("US, BR") into a lookup set.
func authorizedSet(answer string) map[string]bool {
	set := map[string]bool{}
	for code := range strings.SplitSeq(answer, ",") {
		if code = strings.TrimSpace(code); code != "" {
			set[strings.ToLower(code)] = true
		}
	}
	// A right to work in the United States holds in its territories.
	if set["us"] {
		set["pr"], set["gu"], set["vi"] = true, true, true
	}
	return set
}
