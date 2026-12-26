package atsapply

import (
	"slices"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// workAuthWords are the words of plain questions about the right to work, picked from the frequent
// ones on real forms (2026-12-26). A word outside the list is a second matter in the same sentence
// ("... and hold a clearance", "... to drive for work", "... ever been denied ..."), so the question
// goes to the candidate. Add a word only when it cannot change the answer.
var workAuthWords = wordSet(`
	a an the this that these which where who there here it its s be is are am was being been do does have has
	will would can could may might must shall should you your you're you've i i'm i've my we our us
	to in of for at by on with from as and or if so either both any all each every other another one within
	inside upon under per via when while during please yes no

	authorized authorised authorization authorisation eligible eligibility entitled entitlement right rights
	permission permissions permitted permit permits allowed legal legally lawful lawfully law laws valid fully
	unrestricted unlimited immigration proof prove evidence document documents documentation verification verify
	verifying identity establish establishing demonstrate confirm provide produce furnish show present submit
	supply complete original proper form i-9 extent required compliance federal acceptable applicable visa visas
	without sponsorship

	work working works worked employment employed employ employee employer employers job role position positions
	post posting posted vacancy opening opportunity company organization organisation firm office location
	locations country countries city state province region area jurisdiction territory place based located
	situated resides primarily geographic listed listing outlined specified specific stated associated advertised described offered
	offering offer offers apply applying applied application applicant applicants candidate candidates hire hired
	hiring selected chosen given available also want planning serve preferred basis full-time fulltime part-time full time new
	immediately currently current presently now already future ongoing on-going permanent permanently indefinite
	indefinitely start starting begin commencement accept obtain hold possess able ability remain duration course
	contract internship timeline date status type kind question above previous response answer answered

	citizen citizens citizenship resident residents residence residency national foreign alien admitted passport
	green card holder otherwise united unites kingdom union republic roi

	anticipate possible timelines obligations de du
`)

// supportWords are the words that only a question about sponsorship adds.
var supportWords = wordSet(`
	need needs needed needing require requires requiring requirement requirements necessary seek seeking sponsor
	sponsors sponsored sponsoring sponsorships support assistance help government employer-sponsored
	company-sponsored employer-based employment-based immigration-related work-authorization work-permit
	employment-related visa-related visa-sponsorship
	continue continued continuing extend extended extension renew renewal maintain maintaining keep retain attain
	gain qualify ensure change existing transfer transfers transferring commence onboard join pursuing perform
	duties file filing petition petitioner host act action take case process benefit behalf order affiliates
	subsidiaries partners group related similar some additional further part way such like me
	ever someday sometime anytime point whether chance after graduation later near foreseeable int long-term pass dependent depend depends rely tied
	not don't won't no restriction restrictions limitation limitations but including limited
	h-1b h1b h1-b h-1b1 h1b1 tn e-3 o-1 o1 l-1 l1 etc eg ie instance
`)

func wordSet(list string) map[string]bool {
	set := map[string]bool{}
	for word := range strings.FieldsSeq(list) {
		set[word] = true
	}
	return set
}

const wordMarks = "-'’&"

// plainWord is a word as the sets have it: "Employer’s" is "employer".
func plainWord(word string) string {
	return strings.TrimSuffix(strings.ReplaceAll(strings.ToLower(strings.Trim(word, wordMarks)), "’", "'"), "'s")
}

func isKnownWord(word string, sets ...map[string]bool) bool {
	return slices.ContainsFunc(sets, func(set map[string]bool) bool { return set[plainWord(word)] })
}

// nameLeads are the words before a place or an employer: "in Berlin", "require Phoenix Contact to".
var nameLeads = []string{"in", "for", "at", "from", "with", "without", "by", "within", "of", "the", "our", "require", "need", "de", "du"}

// notAName is what a capital would let pass as a place or an employer: a region, for which no list of
// countries is kept here, and "with TS/SCI Clearance".
var notAName = regexp.MustCompile(`(?i)\b(?:(?:north|south|latin|central) america|europe(?:an)?|latam|emea|apac|eea|ue|clearance)\b`)

// unknownWords returns the words of a sentence that are neither in the sets, nor a country, nor the
// name of a place or an employer: a capital after a word that leads to one, and the capitals after it.
func unknownWords(sentence string, sets ...map[string]bool) []string {
	_, words := location.CountriesNamedIn(sentence)
	unknown := notAName.FindAllString(strings.Join(words, " "), -1)
	name := false
	for _, word := range words {
		plain := plainWord(word)
		if plain == "" {
			continue
		}
		capital := unicode.IsUpper([]rune(strings.TrimLeft(word, wordMarks))[0])
		if isKnownWord(word, sets...) {
			name = name && capital && plain != "and" || slices.Contains(nameLeads, plain)
			continue
		}
		if name = name && capital; !name {
			unknown = append(unknown, word)
		}
	}
	return unknown
}
