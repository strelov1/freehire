package atsapply

import (
	"slices"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// workAuthAsk is what a question about the right to work wants to know.
type workAuthAsk int

const (
	// asksSomethingElse is a question no stated fact answers whole.
	asksSomethingElse workAuthAsk = iota
	// asksAuthorized: "Are you authorized to work in the US?"
	asksAuthorized
	// asksSponsorship: "Will you now or in the future require sponsorship?"
	asksSponsorship
	// asksUnsponsored: "Are you authorized to work in the US without sponsorship?", or "for any
	// employer", or "on a permanent basis". A candidate who needs no sponsorship answers "Yes" here
	// and "No" to asksSponsorship.
	asksUnsponsored
)

var (
	// A dot that ends no sentence: "U.S.", "e.g.", "D.A. Davidson".
	abbreviationDot = regexp.MustCompile(`(?i)\b([a-z]|eg|ie|ex|etc|inc|ltd|corp|co|vs|no)\.+`)
	// "(e.g. H-1B visa status)" and "(H-1B, TN, etc.)" illustrate a question and change nothing in it,
	// unless only the note speaks of sponsorship: "employer support (such as visa sponsorship)".
	exampleNote = regexp.MustCompile(`(?i)\s*\((?:(?:eg|ie|ex|examples?|for example|for instance|such as|as in|includes?|including)\b[^)]*|[^)]*\betc\W*)\)`)
	sponsorWord = regexp.MustCompile(`(?i)\b(?:sponsor|without)`)
	// A question and the note that narrows it: "...in the UK? (without a visa or sponsorship)".
	askedSentence = regexp.MustCompile(`(?i)([^?]*[\pL\d][^?]*)\?+(\s*\(without\b[^)]*\))?`)
	sentenceEnd   = regexp.MustCompile(`[.!]\s+[\p{Lu}\d*"“(]`)
	// What stands after a plain question and turns it: "... in the UK? Without requiring sponsorship",
	// "... Answer No if you require sponsorship".
	turnedAfter = regexp.MustCompile(`(?i)\?[^?]*(?:\bwithout\b|\bnot (?:need|require)\b|\b(?:answer|select|mark|indicate|choose|respond)\w*\W+no\W+(?:if|when)\b)`)
	howToAnswer = regexp.MustCompile(`(?i)\b(?:answer|select|mark|indicate|choose|respond)\w*\b[^?]{0,60}?\b(?:yes|no)\b`)
	onVisa      = regexp.MustCompile(`(?i)\b(?:f-?1|j-?1|h-?1-?b1?|h-?4|tn|opt|cpt|ead|non-?immigrant|international candidate|already on one)\b` +
		`|\b(?:on|hold|have|under|your) (?:[\w/-]+ ){0,4}?(?:visas?|permit)\b`)
	// A capital starts a sentence, whatever stands before it: "We cannot sponsor a visa - Are you...".
	questionStart = regexp.MustCompile(`\b(?:Are|Do|Does|Will|Would|Can|Could|Have|Is) (?:you|your|the|this)\b`)

	liveAndWork = regexp.MustCompile(`(?i)\b(?:live|reside|remain|stay|enter)(?: and | or |/)work\b`)
	// "Do you have the necessary visa?" asks for a visa, not for a need.
	necessaryVisa = regexp.MustCompile(`(?i)\b(the|all|any|a) (?:necessary|required|appropriate|proper|valid)\b`)

	// A form may title the question and ask it in a description we do not keep. The titles of the
	// forms checked on 2026-12-26 ask just what they say.
	authorizationTitle = regexp.MustCompile(`(?i)^\W*(?:us |uk )?(?:working|work|employment) (?:authori[sz]ation|eligibility|rights)(?: information| status)?\W*$`)
	sponsorshipTitle   = regexp.MustCompile(`(?i)^\W*(?:(?:visa|employer|employment|work) )?(?:sponsorship|visa requirement)(?: information| status| required| needed)?\W*$`)

	withOrWithout  = regexp.MustCompile(`(?i)\bwith(?:\s+(?:or|and)\s+|/)without\b`)
	withoutSupport = regexp.MustCompile(`(?i)\bwithout\b[^?]{0,90}?\b(?:sponsor|visa|permit|restrict|support|assistance|work pass)\w*` +
		`|\bwith no (?:\w+ ){0,2}?(?:restrict|limit)\w*` +
		`|\b(?:unrestricted|unlimited) (?:\w+ ){0,3}?(?:right|work|authori[sz]|permission|eligib)\w*` +
		`|\bfull,? (?:(?:legal|lawful|unrestricted|permanent|and)[ ,]+){0,3}(?:work(?:ing)? )?(?:rights?|authori[sz]ation|eligibility|permission)\b` +
		`|\bno (?:\w+ ){0,2}?sponsorship\b` +
		`|(?:\bnot|n['’]t|\bnever)[ ,]+(?:(?:now|and|or|in|the|future|currently|presently|ever|either|will|at|any|point|time|during|this|internship)[ ,]+){0,12}(?:need|requir)\w*[^?]{0,60}?\b(?:sponsor|visa)\w*`)
	// "... without a visa", "... without a work permit": whether the candidate holds one now is not among
	// their facts. "Without visa sponsorship" is another matter, so the next word counts.
	withoutPermit = regexp.MustCompile(`(?i)\bwithout (?:(?:needing|requiring|obtaining|the|need|for|of|any|an?|work|employment) ){0,5}(?:visa|permit|work pass|authori[sz]ation)\b(\W+\w+)?`)
	supportNext   = regexp.MustCompile(`(?i)\b(?:sponsor|support|assist|transfer|limit|restrict)`)
	needsSupport  = regexp.MustCompile(`(?i)\b(?:need|requir|necess|seek)\w*[^?]{0,120}?\b(?:sponsor|visa|permit|immigration (?:case|petition|support|assistance|help))` +
		`|\b(?:need|require) (?:\w+ ){0,4}?(?:authori[sz]ation|permission)\b` +
		`|\bhave to\b[^?]{0,40}?\bsponsor|\b(?:depend\w*|rel(?:y|ies|iant)) (?:up)?on\b[^?]{0,60}?\b(?:sponsor|visa)`)
	// Another question before the one about sponsorship ("Are you authorized to work in the US, and will
	// you require sponsorship?") or after it ("... and are you a US citizen?").
	askedFirst = regexp.MustCompile(`(?i)\b(?:are|do) you\b[^?]{0,40}?\b(?:authori[sz]ed|eligible|entitled|right to work|citizen|resident|green card|permit)\b` +
		`|\b(?:are you|do you have)\b[^?]*?\band (?:do|will|would) you\b`)
	askedNext = regexp.MustCompile(`(?i)\band (?:are|do|have) you\b`)
	// A right that depends on nobody and does not end.
	lastingRight = regexp.MustCompile(`(?i)\b(?:any|all|every) (?:\w+ ){0,2}?(?:employers?|company)\b|\bpermanently\b|\bpermanent (?:basis|right|work|legal|authori[sz])\w*|\bindefinite(?:ly)?\b|\bon-?going\b|\b(?:in|and)(?: the)? future\b`)

	supportWord = regexp.MustCompile(`(?i)\b(?:sponsor\w*|visas?|permits?)\b`)
	holdsPermit = regexp.MustCompile(`(?i)\b(?:have|hold|possess)\b[^?]{0,40}\b(?:permit|visa)\b|\bpermit to work\b`)
	aboutWork   = regexp.MustCompile(`(?i)\b(?:work|employ)`)
	rightToWork = regexp.MustCompile(
		`(?i)\b(?:authori[sz]ed|authori[sz]ation|eligible|eligibility|entitled|entitlement|rights?|permissions?|permit|permitted|allowed|legally (?:able|available)|visa)\b` +
			`[^?]{0,60}?\b(?:to|for)\s+(?:\w+[ ,/]+){0,4}?(?:work|employment|employed)\b` +
			`|\blegally work\b|\b(?:have|hold|possess|valid|current|proof|evidence|verif\w*|document\w*)\b` +
			`[^?]{0,50}\b(?:work|working|employment)[ -](?:authori[sz]ation|eligibility|permit|permission|rights?|visa)\b`)

	// theirOwnTerms make the answer depend on the candidate's address or on the terms of their
	// authorization: "in the country where you live", "Is your current authorization ...".
	theirOwnTerms = regexp.MustCompile(`(?i)\b(?:you|i|i['’]m)\s+(?:\w+\s+){0,3}(?:locat|based|liv|resid)|\b(?:and|or) (?:\w+ ){0,3}?(?:reside|live|based|living|residing)\b` +
		`|\byour (?:\w+ ){0,3}(?:country|location|residence|home)\b|\b(?:is|does|has|will|would) your\b`)

	// "Are you currently in Riyadh and eligible to work in KSA?": the first half is not ours to confirm.
	joinedRight = regexp.MustCompile(`(?i)\band (?:(?:are|you|legally|currently) ){0,3}(?:authori[sz]ed|eligible|entitled|permitted|allowed)\b`)

	orWord      = regexp.MustCompile(`(?i)\bor\b`)
	citizenship = regexp.MustCompile(`(?i)\b(?:citizen|passport|residen|green card|US nationals?\b|nationals? of\b)`)
	workPapers  = regexp.MustCompile(`(?i)\b(?:authori[sz]|permit|visa|right to work)`)
)

// readWorkAuthQuestion says what a label asks about the right to work, and returns the sentence
// that asks it.
//
// answertopic.IsWorkAuthorization is wide on purpose, so labels it matches also ask "Have you ever
// been deemed ineligible to participate in a federal healthcare program?" and "Are you Board
// Eligible?". The candidate's countries answer neither, and a wrong answer here is a false statement
// to an employer: whatever does not read plainly, or has a word that does not belong (unknownWords),
// is asksSomethingElse.
func readWorkAuthQuestion(label string) (ask workAuthAsk, sentence string) {
	sentence, ok := askingSentence(label)
	if !ok {
		return asksSomethingElse, ""
	}
	switch {
	case authorizationTitle.MatchString(sentence):
		return asksAuthorized, sentence
	case sponsorshipTitle.MatchString(sentence):
		return asksSponsorship, sentence
	}
	ask = workAuthAskOf(sentence)
	known := []map[string]bool{workAuthWords, supportWords}
	if ask == asksAuthorized {
		known = known[:1]
	}
	if len(unknownWords(sentence, known...)) > 0 || ask != asksSponsorship && claimsCitizenship(sentence) || instructsVisaHolders(label) {
		return asksSomethingElse, ""
	}
	switch {
	case ask == asksAuthorized && lastingRight.MatchString(sentence):
		return asksUnsponsored, sentence
	case ask == asksAuthorized && turnedAfter.MatchString(label):
		return asksSomethingElse, ""
	}
	return ask, sentence
}

func workAuthAskOf(sentence string) workAuthAsk {
	if permit := withoutPermit.FindStringSubmatch(sentence); permit != nil && !supportNext.MatchString(permit[1]) {
		return asksSomethingElse
	}
	if !withOrWithout.MatchString(sentence) {
		if withoutSupport.MatchString(sentence) {
			if needsSupport.MatchString(withoutSupport.ReplaceAllString(sentence, "?")) || !aboutWork.MatchString(sentence) || theirOwnTerms.MatchString(sentence) || deniesRight.MatchString(sentence) {
				return asksSomethingElse
			}
			return asksUnsponsored
		}
		if at := needsSupport.FindStringIndex(sentence); at != nil {
			if first := askedFirst.FindStringIndex(sentence); first != nil && first[1] <= at[0] || askedNext.MatchString(sentence[at[0]:]) {
				return asksSomethingElse
			}
			return asksSponsorship
		}
		if supportWord.MatchString(sentence) && !holdsPermit.MatchString(sentence) {
			return asksSomethingElse
		}
	}
	if !rightToWork.MatchString(sentence) || theirOwnTerms.MatchString(sentence) || deniesRight.MatchString(sentence) {
		return asksSomethingElse
	}
	if at := joinedRight.FindStringIndex(sentence); at != nil && !statesRight.MatchString(sentence[:at[0]]) {
		return asksSomethingElse
	}
	return asksAuthorized
}

// claimsCitizenship reports whether "Yes" would state a citizenship or a permanent residence, which
// the candidate has not stated. A question that takes a work permit just as well ("a US citizen or
// authorized to work in the US") does not.
func claimsCitizenship(sentence string) bool {
	return citizenship.MatchString(sentence) && !slices.ContainsFunc(orWord.Split(sentence, -1), func(alternative string) bool {
		return workPapers.MatchString(alternative) && !citizenship.MatchString(alternative)
	})
}

// instructsVisaHolders reports whether the form says after its question how to answer on a visa
// ("Answer Yes if you hold an EAD"). Whether the candidate is on one is not among their facts.
func instructsVisaHolders(label string) bool {
	_, after, _ := strings.Cut(label, "?")
	return howToAnswer.MatchString(after) && onVisa.MatchString(after)
}

// plainText folds what does not change the question: spaces, dots inside a sentence, examples.
func plainText(label string) string {
	text := abbreviationDot.ReplaceAllString(strings.Join(strings.Fields(label), " "), "$1")
	if bare := exampleNote.ReplaceAllString(text, ""); supportWord.MatchString(bare) || !sponsorWord.MatchString(text) {
		text = bare
	}
	text = liveAndWork.ReplaceAllString(text, "work")
	return necessaryVisa.ReplaceAllString(text, "$1")
}

// askingSentence returns the one sentence of a label that asks: the one before the question mark, or
// the whole label when it is a single sentence without one. A label with two questions, or with
// several statements and none, has no such sentence.
func askingSentence(label string) (string, bool) {
	text := plainText(label)
	questions := askedSentence.FindAllStringSubmatch(text, -1)
	switch len(questions) {
	case 0:
		if sentenceEnd.MatchString(text) {
			return "", false
		}
		return fromStart(text)
	case 1:
		sentence := questions[0][1]
		if ends := sentenceEnd.FindAllStringIndex(sentence, -1); ends != nil {
			sentence = strings.TrimLeftFunc(sentence[ends[len(ends)-1][0]+1:], unicode.IsSpace)
		}
		sentence, ok := fromStart(sentence)
		return sentence + questions[0][2], ok
	}
	return "", false
}

// fromStart cuts what a list marker, a bracket or a missing dot runs together with the question of a
// sentence. A sentence where two questions start has no such part.
func fromStart(sentence string) (string, bool) {
	switch starts := questionStart.FindAllStringIndex(sentence, -1); len(starts) {
	case 0:
		return sentence, true
	case 1:
		return sentence[starts[0][0]:], true
	}
	return "", false
}
