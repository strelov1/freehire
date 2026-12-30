package atsapply

import (
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/dict/answertopic"
)

// This file holds the answers the standard, non-free-text application questions take from
// structured facts: a demographic disclosure's decline option, work authorization against
// the posting's country, English level from the CV, where the candidate heard about the job,
// and work mode / relocation from the job-search preferences. Every one of them either picks
// an option the form itself offers or parks; none is ever drafted, and preview and submit
// both come through here (Resolve).

// Facts is what the resolver knows about the posting an attempt is for.
type Facts struct {
	// JobCountries are the posting's ISO 3166-1 alpha-2 codes (jobs.countries). Empty means
	// unknown: a work-authorization question that names no country itself then parks.
	JobCountries []string
	// JobID is jobs.id, which keys what the candidate answered for this posting alone.
	JobID int64
}

// demographicTerms names a demographic disclosure: the EEO categories an employer may ask
// about and the candidate may decline. Substring stems, case-insensitive.
//
// Deliberately a SUBSET of sensitiveTerms (sensitive.go): salary and compensation are
// sensitive but are not disclosures, and a diversity CONSENT ("diversi") is not a question
// with a demographic value to withhold.
var demographicTerms = []string{
	"gender", "race", "ethnic", "veteran", "disab", "sexual orientation", "transgender",
	"national origin", "religi",
	"gênero", "género", "geschlecht", "raça", "raza", "etni", "раса", "национальност",
	"deficiên", "discapacidad", "behinderung", "handicap", "инвалид",
	"orientação sexual", "orientación sexual",
	"nacionalid", "nationalit", "genétic", "genetisch",
}

// declineOptionLabels are what a form calls the choice that withholds a demographic answer.
// Compared against the WHOLE option label (folded: trimmed, lower-cased, punctuation and
// diacritics dropped), never as a substring: "Prefer to self-identify" is a demographic
// value, and so is "I am a protected veteran, but I choose not to self-identify the
// classifications to which I belong".
var declineOptionLabels = []string{
	"decline to self identify", "decline self identify", "decline to answer",
	"prefer not to say", "prefer not to respond", "prefer not to answer",
	"prefer not to disclose", "prefer not to self identify",
	"i dont wish to answer", "i don t wish to answer", "i do not wish to answer",
	"i do not want to answer", "i dont want to answer", "i don t want to answer",
	"i elect not to self identify", "i choose not to self identify",
	"i choose not to provide this information", "i prefer not to answer",
	"choose not to answer", "do not wish to answer", "rather not say", "no comment",
	"would rather not say", "would rather not answer", "decline to share",
	"prefer not to indicate", "prefer not to self identify",
	// No self-description is a decline: "Prefer to self describe" and "Prefer to self identify"
	// are offers of a demographic value, and stay out. So does the veteran option that merely
	// ENDS in one ("...but I choose not to self-identify...", see isDeclineOption).
	// The same choice in the other languages the catalogue's forms use.
	"prefiro nao responder", "prefiro nao informar", "no deseo responder",
	"prefiero no responder", "prefiero no contestar", "je prefere ne pas repondre",
	"prefer non rispondere", "keine angabe", "ne mogu otvetit",
}

// notAQuestionTerms are the wording of an employer's POLICY, not a question about the
// candidate: an application attestation or an equal-opportunity statement. Its text names
// the EEO categories ("does not discriminate on the basis of race, color, religion, sex,
// national origin, disability, veteran status") — every demographic term there is — and
// often "I authorize the employer to contact references". Matched before the categories,
// so neither the decline rule nor the work-authorization rule touches it: the choice it
// offers is "Affirm | Decline" for the whole application, and not this resolver's to make.
var notAQuestionTerms = []string{
	"discriminat", "equal opportunity", "affirmative action", "on the basis of",
	"equal-opportunity", "does not discriminate",
}

// isDemographicLabel reports whether a label asks the candidate to state a demographic
// category: gender, race/ethnicity, disability, veteran status, sexual orientation,
// transgender experience, nationality, national origin or religion. An attestation whose
// policy text merely names those categories is not one (notAQuestionTerms).
func isDemographicLabel(label string) bool {
	return !containsAnyTerm(label, notAQuestionTerms) && containsAnyTerm(label, demographicTerms)
}

// isWorkAuthLabel reports whether a question asks about the candidate's right to work in a
// country. The wording is answertopic's, the same list the answer bank refuses to recall and
// the review screen offers no input for: a question parked here that the bank would recall is
// one the candidate answers on every retry and never sees used. Wider than sensitiveTerms'
// "authoriz"/"visa"/"sponsor": it also carries the British "authoris", eligibility and "work
// permit", which the sensitive gate missed and the model was drafting. Policy boilerplate
// ("I authorize ... to contact references") is not one (notAQuestionTerms), unless the label rule for
// sponsorship would answer it: "We are an equal opportunity employer. Are you authorized to work in
// the US without visa sponsorship?"
func isWorkAuthLabel(label string) bool {
	return answertopic.IsWorkAuthorization(label) &&
		(!containsAnyTerm(label, notAQuestionTerms) || containsAllTerms(label, sponsorshipKeywords))
}

// resolveDecline answers a demographic disclosure with the form's own decline option.
func resolveDecline(f MergedField, answers map[string]string) (ResolvedField, bool) {
	if !isDemographicLabel(f.Label) {
		return ResolvedField{}, false
	}
	if value, ok := declineOption(f); ok {
		return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true
	}
	return ResolvedField{}, false
}

// declineOption returns the value of the ONE option that withholds a demographic answer. A
// form offering none, or two differently-worded declines, leaves the question with the
// candidate: the first has nothing to decline into, and in the second either choice is a
// guess the candidate did not make.
func declineOption(f MergedField) (string, bool) {
	var found string
	matches := 0
	for _, opt := range f.Options {
		if isDeclineOption(opt.Label) {
			found = opt.Value
			matches++
		}
	}
	return found, matches == 1
}

// isDeclineOption reports whether an option label is a decline: the WHOLE label, never a
// suffix. A UK-style group list entry that merely ends in a "prefer not to" phrase ("White
// - Prefer not to say") still names a racial group, and picking it with no ethnicity fact
// would assert that group to the employer; a form offering only those leaves the question
// with the candidate. So does "I am a protected veteran, but I choose not to self-identify
// the classifications to which I belong": a veteran value.
func isDeclineOption(label string) bool {
	return slices.Contains(declineOptionLabels, foldOption(label))
}

// foldOption makes an option label comparable: lower-case, accented Latin letters folded to
// ASCII, every non-letter run collapsed to one space. "I don't wish to answer" and "Prefiro
// não responder" then meet their entries whichever spelling a form uses.
func foldOption(label string) string {
	repl := strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
		"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n",
	)
	lower := strings.ToLower(repl.Replace(label))
	return strings.Join(strings.FieldsFunc(lower, func(r rune) bool { return r > 127 || !isASCIIAlnum(r) }), " ")
}

// isASCIIAlnum reports whether r is an ASCII letter or digit. Digits stay: a CEFR code is a
// letter and one ("c1").
func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// englishLevelRanks orders English proficiency words and CEFR codes from lowest to highest,
// so a CV level is matched to an offered option of the SAME rank. The same rank, never the
// "closest": a neighbouring one would over- or under-state the candidate's proficiency.
var englishLevelRanks = [][]string{
	{"a1", "beginner", "basic", "elementary", "none", "limited"},
	{"a2", "pre intermediate"},
	{"b1", "intermediate", "conversational"},
	{"b2", "upper intermediate", "fluent"},
	{"c1", "advanced", "professional"},
	{"c2", "native", "bilingual", "proficient"},
}

// englishLevelRank returns the rank of a level word, if it is one.
func englishLevelRank(word string) (int, bool) {
	folded := foldOption(word)
	for rank, words := range englishLevelRanks {
		if slices.Contains(words, folded) {
			return rank, true
		}
	}
	return 0, false
}

// isEnglishLevelLabel reports whether a question asks HOW WELL the candidate speaks English.
// Both a naming of the language and a word for proficiency, so "Do you speak English?" (a
// yes/no that is not a level) and a question about another language stay out.
func isEnglishLevelLabel(label string) bool {
	lower := strings.ToLower(label)
	if !strings.Contains(lower, "english") {
		return false
	}
	return containsAnyTerm(lower, []string{"level", "proficien", "rate your", "spoken english"})
}

// resolveEnglishLevel answers an English-level SELECT from the CV's own entry for English
// (the english_level answer key): the ONE offered option whose rank equals the CV's. The
// same rank, never the nearest. A free-text level question is not answered here (the CV's
// word in a text box is a draft); no option of that rank, and the question parks.
func resolveEnglishLevel(f MergedField, answers map[string]string) (ResolvedField, bool) {
	level, stated := firstStated(answers, []string{"english_level"})
	if !stated || !isEnglishLevelLabel(f.Label) {
		return ResolvedField{}, false
	}
	rank, known := englishLevelRank(level)
	if !known {
		return ResolvedField{}, false
	}
	var found string
	matches := 0
	for _, opt := range f.Options {
		if r, ok := optionRank(opt.Label); ok && r == rank {
			found = opt.Value
			matches++
		}
	}
	return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: found}, matches == 1
}

// optionRank ranks an offered option: by a CEFR code it carries first ("Limited [A2]"),
// and only when it names none by its first proficiency word. A code is the form's own scale
// and the more precise signal; the word beside it can be off by a step ("Basic [B1]" on
// one form, "Basic" is A1 on another).
func optionRank(label string) (int, bool) {
	folded := foldOption(label)
	words := strings.Fields(folded)
	for _, word := range words {
		if len(word) == 2 && word[0] >= 'a' && word[0] <= 'c' && word[1] >= '1' && word[1] <= '2' {
			return englishLevelRank(word)
		}
	}
	// A multiword level is read whole before any single word, so "Upper Intermediate" is B2
	// and not the B1 that "intermediate" alone would make it.
	for rank, level := range englishLevelRanks {
		for _, phrase := range level {
			if strings.Contains(phrase, " ") && containsAnyWholePhrase(folded, []string{phrase}) {
				return rank, true
			}
		}
	}
	for _, word := range words {
		if r, ok := englishLevelRank(word); ok {
			return r, true
		}
	}
	return 0, false
}

const workAuthUnanswered = "work authorization is answered only from the candidate's stated countries or sponsorship answer"

// resolveStandard answers, from a structured fact, the standard questions keyed by their
// label. Exactly one of the three holds:
//
//   - ok: answered from a fact, or by the form's own decline option;
//   - park != "": the label is one of this file's categories and nothing answered it, so the
//     question parks rather than fall through to the answer bank or the drafter (an optional
//     one stays blank);
//   - neither: the label is none of them, or the field is optional. The ordinary sources apply.
func resolveStandard(f MergedField, answers map[string]string, facts Facts) (resolved ResolvedField, park string, ok bool) {
	// A consent box is the candidate's own act, and its legal text names offices and places
	// without asking about any: no standard rule and no fact reads it. Only the standing
	// consent (resolvePrivacyConsent) or their own yes to this very text does. A box with no
	// label is keyed by its id, which every employer shares, so nothing banked answers it.
	if isPageConsentBox(f) {
		if key, banked := matchBankAnswerKey(f); banked && f.Label != "" {
			if value, stated := firstStated(answers, []string{key}); stated && isAffirmative(value) {
				return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, "", true
			}
		}
		return ResolvedField{}, "a consent box is answered by the standing consent or by the candidate", false
	}
	if !f.Required {
		// The label rules read an optional question too, and give every one with "visa" and "sponsor"
		// in it the same answer.
		if isWorkAuthLabel(f.Label) && !sponsorshipAnswers(f.Label, answers, facts) {
			return ResolvedField{}, workAuthUnanswered, false
		}
		return ResolvedField{}, "", false
	}
	// A compound ask across two categories ("willing to work on-site AND legally authorized to
	// work in this country"): the first resolver would answer from its own fact alone, and the
	// other category's conflicting fact would never be consulted. No one resolver establishes
	// the whole answer, so it parks.
	if categories(f.Label) > 1 {
		return ResolvedField{}, "the question spans two standard categories, and no single fact answers it whole", false
	}
	for _, resolve := range []func(MergedField, map[string]string) (ResolvedField, bool){
		resolveDecline, resolveEnglishLevel, resolveHearAbout, resolveWorkMode,
	} {
		if resolved, ok := resolve(f, answers); ok {
			return resolved, "", true
		}
	}
	if resolved, park, ok := resolvePhoneCountry(f, answers); ok || park != "" {
		return resolved, park, ok
	}
	if resolved, ok := resolveWorkAuth(f, answers, facts); ok {
		return resolved, "", true
	}
	switch {
	case isDemographicLabel(f.Label):
		if len(f.Options) == 0 {
			return ResolvedField{}, "demographic questions are the candidate's own to answer", false
		}
		return ResolvedField{}, "no option to decline this demographic question was offered", false
	case isWorkAuthLabel(f.Label):
		// A free-text sponsorship question is the one exception: labelAnswerKeyFor fills it
		// with the candidate's own yes/no. Any other free-text work-authorization question
		// parks, or "authorized_countries" ("US, BR") would land in the text box as is.
		if key, matched := matchLabelAnswerKey(f.Label); matched && key == "visa_sponsorship_needed" && len(f.Options) == 0 &&
			sponsorshipAnswers(f.Label, answers, facts) {
			return ResolvedField{}, "", false
		}
		return ResolvedField{}, workAuthUnanswered, false
	case isWorkModeLabel(f.Label):
		return ResolvedField{}, "relocation and on-site questions are answered only from the candidate's stated preferences", false
	case containsAnyTerm(f.Label, hearAboutTerms):
		return ResolvedField{}, "the form offers no job-board, Other or website option for where the candidate heard about the job", false
	case isEnglishLevelLabel(f.Label):
		return ResolvedField{}, "the form offers no option matching the candidate's stated English level", false
	}
	return ResolvedField{}, "", false
}

// isStandardLabel reports whether a label is one of this file's categories — whether or not a
// fact answers it. draftable and bankedChoice refuse them all: a standard question is
// answered by its fact or parks, and the model must not undo the park with a guess.
func isStandardLabel(label string) bool {
	return categories(label) > 0
}

// categories counts how many of this file's categories a label belongs to.
func categories(label string) int {
	n := 0
	for _, is := range []func(string) bool{isWorkModeLabel, isWorkAuthLabel, isDemographicLabel, isEnglishLevelLabel,
		func(l string) bool { return containsAnyTerm(l, hearAboutTerms) }} {
		if is(label) {
			n++
		}
	}
	return n
}

// isWorkModeLabel reports whether a question is a relocation or an on-site/hybrid ask —
// whether or not a preference states the answer.
func isWorkModeLabel(label string) bool {
	if strings.Contains(strings.ToLower(label), "relocat") {
		return true
	}
	return containsAnyTerm(label, onsiteTerms)
}

var onsiteTerms = []string{"onsite", "on-site", "on site", "in person", "in-person", "office", "hybrid"}
