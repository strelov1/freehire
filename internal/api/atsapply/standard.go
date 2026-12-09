package atsapply

import (
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/applyform"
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
	// unknown: a work-authorization question that depends on it then parks.
	JobCountries []string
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
// country. Wider than sensitiveTerms' "authoriz"/"visa"/"sponsor": it also carries the
// British "authoris", the "work authorisation status" phrasings and "work permit", which the
// sensitive gate missed and the model was drafting. Policy boilerplate ("I authorize ... to
// contact references") is not one (notAQuestionTerms).
func isWorkAuthLabel(label string) bool {
	return !containsAnyTerm(label, notAQuestionTerms) && containsAnyTerm(label, workAuthTerms)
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

// isDeclineOption reports whether an option label is a decline: the whole label, or — for the
// UK-style group lists ("White - Prefer not to say") — one that merely ENDS in a "prefer
// not to" phrase. No other suffix is accepted: "I am a protected veteran, but I choose not
// to self-identify the classifications to which I belong" is a veteran value.
func isDeclineOption(label string) bool {
	folded := foldOption(label)
	if slices.Contains(declineOptionLabels, folded) {
		return true
	}
	for _, suffix := range []string{" prefer not to say", " prefer not to respond", " prefer not to answer"} {
		if strings.HasSuffix(folded, suffix) {
			return true
		}
	}
	return false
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
	words := strings.Fields(foldOption(label))
	for _, word := range words {
		if len(word) == 2 && word[0] >= 'a' && word[0] <= 'c' && word[1] >= '1' && word[1] <= '2' {
			return englishLevelRank(word)
		}
	}
	for _, word := range words {
		if r, ok := englishLevelRank(word); ok {
			return r, true
		}
	}
	return 0, false
}

// workAuthTerms name a question about the candidate's right to work: authorization,
// eligibility, a permit, right to work, a visa or sponsorship.
var workAuthTerms = []string{
	"authoriz", "authoris", "eligib", "work permit", "permit to work", "right to work",
	"work visa", "visa", "sponsor", "employment eligibility", "legally entitled to work",
}

// sponsorshipTerms distinguish "do you NEED sponsorship / a visa" from "are you authorized".
var sponsorshipTerms = []string{"sponsor", "visa", "work permit"}

// asksSponsorship reports whether a question asks whether the candidate needs sponsorship or
// a work visa, as opposed to whether they are already allowed to work.
func asksSponsorship(label string) bool {
	return containsAnyTerm(label, sponsorshipTerms)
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

// hearAboutTerms name the question about where the candidate found the job. Employers drop
// their own name into it ("How did you hear about Acme?"), so these match the asking. A
// follow-up ("If you selected Employee Referral ..., please specify") matches none of them.
var hearAboutTerms = []string{
	"how did you hear", "how did you find out", "how did you learn", "how did you first learn",
	"how did you discover",
	"where did you hear", "where did you learn about", "where did you find", "how you heard",
	"what brought you to", "how did you come across", "how did you find this",
	"como você conheceu", "como voce conheceu", "comment avez-vous connu", "wie sind Sie auf",
}

// hearAboutSources are offered options that are a job board IN GENERAL, in the words forms
// use. Only the generic words: a NAMED board ("Indeed", "Glassdoor", "LinkedIn") is not
// picked, because the candidate came through freehire and picking Indeed would say they
// saw it there. A substring of the folded label: the option is "Job Board (Indeed, LinkedIn,
// etc)" — generic in the front, which is what is matched.
var hearAboutSources = []string{"job board", "job portal", "job posting", "job site", "job website"}

// resolveHearAbout answers where the candidate found the job: a select takes the form's
// job-board option, else its "Other", else the employer's own website option; free text
// answers "Job board". One option of a kind, and nothing of a kind → false, so the question
// is left to the candidate. freehire.me is a job board, which is what makes this a fact
// rather than a story.
func resolveHearAbout(f MergedField, answers map[string]string) (ResolvedField, bool) {
	if !f.Required || !containsAnyTerm(f.Label, hearAboutTerms) {
		return ResolvedField{}, false
	}
	fill := func(value string) (ResolvedField, bool) {
		return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true
	}
	if len(f.Options) == 0 {
		return fill("Job board")
	}
	for _, pick := range []func(applyform.Option) bool{
		func(o applyform.Option) bool { return containsAnyTerm(o.Label, hearAboutSources) },
		func(o applyform.Option) bool { return foldOption(o.Label) == "other" },
		func(o applyform.Option) bool {
			return containsAnyTerm(o.Label, []string{"website", "career site", "career page"})
		},
	} {
		value, ok := soleOption(f.Options, pick)
		if ok {
			return fill(value)
		}
	}
	return ResolvedField{}, false
}

// soleOption returns the value of the one option matching pick, when exactly one does.
func soleOption(options []applyform.Option, pick func(applyform.Option) bool) (string, bool) {
	var value string
	matches := 0
	for _, opt := range options {
		if pick(opt) {
			value, matches = opt.Value, matches+1
		}
	}
	return value, matches == 1
}

// residencyTerms mark a relocation question that also asks where the candidate lives now
// ("Are you based in Munich or willing to relocate?"): a "No" would then claim they are not
// based there, which no preference states.
var residencyTerms = []string{"based", "reside", "resides", "residing", "resident", "location", "located", "live", "living", "local"}

// resolveWorkMode answers a relocation or on-site question from the job-search profile's
// explicit preferences (screening_answers.willing_to_relocate; location_preferences.
// work_modes), and only a plain Yes/No one:
//
//   - relocation: the candidate's own stated willingness, unless the question also asks
//     where they live;
//   - on-site / hybrid: "No" when the accepted modes exclude both, "Yes" when they include
//     the asked mode — unless the question fixes a schedule ("3 days a week"), which an
//     accepted mode does not commit the candidate to.
//
// No preference stated parks, as before. "Comfortable working remotely?" is not an on-site
// question and is left alone.
func resolveWorkMode(f MergedField, answers map[string]string) (ResolvedField, bool) {
	if !f.Required {
		return ResolvedField{}, false
	}
	yes, no, ok := plainYesNo(f)
	if !ok {
		return ResolvedField{}, false
	}
	fill := func(value string) (ResolvedField, bool) {
		return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true
	}
	label := strings.ToLower(f.Label)
	if strings.Contains(label, "relocat") && !containsAnyWholePhrase(f.Label, residencyTerms) && !containsAnyTerm(label, []string{"commut"}) {
		// The screening answer first (the candidate's own yes/no for application forms, and one
		// they can withdraw); an OPEN job-search preference states "yes" when they gave none.
		// It never states "no": a closed flag with no destinations chosen is not a refusal.
		switch strings.ToLower(strings.TrimSpace(answers["willing_to_relocate"])) {
		case "yes":
			return fill(yes)
		case "no":
			return fill(no)
		}
		if strings.EqualFold(strings.TrimSpace(answers["relocation_open"]), "yes") {
			return fill(yes)
		}
		return ResolvedField{}, false
	}

	// A split week ("4 days from the office and 1 day per week from home") is a hybrid ask
	// without the word.
	asksHybrid := strings.Contains(label, "hybrid") || (containsAnyTerm(label, []string{"office", "on-site", "onsite"}) && strings.Contains(label, "home"))
	asksOnsite := containsAnyTerm(label, onsiteTerms[:len(onsiteTerms)-1])
	if !asksHybrid && !asksOnsite {
		return ResolvedField{}, false
	}
	var modes []string
	for mode := range strings.SplitSeq(answers["work_modes"], ",") {
		if mode = foldOption(mode); mode != "" {
			modes = append(modes, mode)
		}
	}
	if len(modes) == 0 {
		return ResolvedField{}, false
	}
	accepted := func(mode string) bool { return slices.Contains(modes, mode) }
	// Relocation, commuting or travel beside the mode: a mode preference states none of them, so
	// even the refusal parks — "No" to "willing to relocate or commute" would refuse the
	// relocation.
	if containsAnyTerm(label, []string{"relocat", "commut", "travel", "transport"}) {
		return ResolvedField{}, false
	}
	// The accepted modes are an explicit closed list (remote | hybrid | onsite): a mode not
	// on it is declined outright — a schedule or a named place makes no difference, the
	// candidate does not accept the mode at all.
	if !(asksOnsite && accepted("onsite")) && !(asksHybrid && accepted("hybrid")) {
		// An office ask a hybrid-accepting candidate could satisfy either way is not declined:
		// "2 days from the office" may be the very hybrid they accept. Only a plainly
		// full-time on-site ask is a refusal.
		if accepted("hybrid") && asksOnsite && !strings.Contains(label, "hybrid") &&
			!containsAnyTerm(label, []string{"fully", "100%", "full-time", "no remote", "not remote", "every day"}) {
			return ResolvedField{}, false
		}
		return fill(no)
	}
	// A "Yes" commits to more than the mode when the question also fixes a schedule ("3 days a
	// week", "the listed schedule"), names a place or the employer ("on-site in Fort Worth,
	// Texas"; any capitalised word that is not sentence-initial), or points at the job
	// description: accepting on-site says nothing about any of that.
	if containsAnyTerm(label, append(slices.Clone(scheduleTerms), "job description", "the listed")) || hasProperNoun(f.Label) {
		return ResolvedField{}, false
	}
	return fill(yes)
}

// scheduleTerms fix how often, or when, the candidate would be on site.
var scheduleTerms = []string{"days a week", "days per week", "days each week", "days from the", "day a week",
	"times a week", "days a month", "mondays", "tuesdays", "wednesdays", "thursdays", "fridays", "mon,", "tue",
	"schedule", "a minimum of", "at least"}

// hasProperNoun reports whether text carries a capitalised word that is not the first word
// of a sentence: a named place or employer ("in Fort Worth, Texas", "at our Miami office",
// "the Awin office"). The first word of a sentence is capitalised whatever it is, and so is
// a lone "I".
func hasProperNoun(text string) bool {
	sentenceStart := true
	for _, raw := range strings.Fields(text) {
		word := strings.Trim(raw, ",.;:!?'\"()")
		if sentenceStart || word == "I" {
			sentenceStart = isSentenceEnd(raw)
			continue
		}
		if len(word) >= 3 && word[0] >= 'A' && word[0] <= 'Z' && !strings.ContainsAny(word[1:], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
			return true
		}
		sentenceStart = isSentenceEnd(raw)
	}
	return false
}

// isSentenceEnd reports whether a word ends a sentence, so the next one is sentence-initial.
func isSentenceEnd(word string) bool {
	return strings.HasSuffix(word, ".") || strings.HasSuffix(word, "!") || strings.HasSuffix(word, "?") || strings.HasSuffix(word, ":")
}

// resolveStandard answers, from a structured fact, the standard questions keyed by their
// label. Exactly one of the three holds:
//
//   - ok: answered from a fact, or by the form's own decline option;
//   - park != "": the label is one of this file's categories and nothing answered it, so the
//     question parks rather than fall through to the answer bank or the drafter;
//   - neither: the label is none of them, or the field is optional. The ordinary sources apply.
func resolveStandard(f MergedField, answers map[string]string, facts Facts) (resolved ResolvedField, park string, ok bool) {
	if !f.Required {
		return ResolvedField{}, "", false
	}
	for _, resolve := range []func(MergedField, map[string]string) (ResolvedField, bool){
		resolveDecline, resolveEnglishLevel, resolveHearAbout, resolveWorkMode,
	} {
		if resolved, ok := resolve(f, answers); ok {
			return resolved, "", true
		}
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
		if key, matched := matchLabelAnswerKey(f.Label); matched && key == "visa_sponsorship_needed" && len(f.Options) == 0 {
			return ResolvedField{}, "", false
		}
		return ResolvedField{}, "work authorization is answered only from the candidate's stated countries or sponsorship answer", false
	case isWorkModeLabel(f.Label):
		return ResolvedField{}, "relocation and on-site questions are answered only from the candidate's stated preferences", false
	case containsAnyTerm(f.Label, hearAboutTerms):
		return ResolvedField{}, "the form offers no job-board, Other or website option for where the candidate heard about the job", false
	case isEnglishLevelLabel(f.Label):
		return ResolvedField{}, "the form offers no option matching the candidate's stated English level", false
	}
	return ResolvedField{}, "", false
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
