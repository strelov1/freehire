package atsapply

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// ResolvedField is one field ready to fill, with the exact value the widget expects: an
// option's platform value for a select/checkbox_group, the answer text verbatim otherwise.
type ResolvedField struct {
	ID    string
	Kind  string
	Multi bool
	Value string
}

// Plan is the outcome of resolving every merged field against a candidate's known answers.
type Plan struct {
	Fields   []ResolvedField
	Unmapped []autoapply.UnmappedField
}

// FullyResolved reports whether every required question was answered; Submit gates on it.
func (p Plan) FullyResolved() bool {
	return len(p.Unmapped) == 0
}

// answerKeyFor maps a field's DOM identifier to its key in the answers map
// (candidateprofile.Profile.Fields()). Greenhouse's identity fields already share the key
// names; candidate-location is its one alias. Ashby names its controls
// "_systemfield_name" / "_systemfield_email" (ingest/applyform/ashby.go).
// "_systemfield_resume" needs no entry: isResumeField matches it by label.
//
// "country" deliberately has no key: the profile has one combined `location` string, so a
// posting requiring a separate country always parks until the answer source widens.
var answerKeyFor = map[string]string{
	"first_name": "first_name",
	"last_name":  "last_name",
	// Workable's control names for the same two fields.
	"firstname": "first_name",
	"lastname":  "last_name",
	// Workable's `address`, required on the same form, answered from the profile's location.
	// By id and never by label: "Email address" and "IP address" are labels too.
	"address":   "location",
	"full_name": "full_name",
	// Recruitee's control name for the same field.
	"name": "full_name",
	// Teamtailor's control names, all under candidate[...] (ingest/applyform/teamtailor.go).
	"candidate[first_name]":   "first_name",
	"candidate[last_name]":    "last_name",
	"candidate[email]":        "email",
	"candidate[phone]":        "phone",
	"email":                   "email",
	"phone":                   "phone",
	"location":                "location",
	"candidate-location":      "location",
	"linkedin":                "linkedin",
	"github":                  "github",
	"portfolio":               "portfolio",
	"authorized_countries":    "authorized_countries",
	"visa_sponsorship_needed": "visa_sponsorship_needed",
	"desired_salary":          "desired_salary",
	"notice_period":           "notice_period",
	"willing_to_relocate":     "willing_to_relocate",
	"age_18_or_older":         "age_18_or_older",
	// Greenhouse's own field id for "Preferred First Name" (optional on that template).
	"preferred_name":     "first_name",
	"_systemfield_name":  "full_name",
	"_systemfield_email": "email",
	// Manatal names its built-in candidate fields by slug (ingest/applyform/manatal.go);
	// full_name and email already share the keys above. Its notice period is a select of
	// durations (matchNoticePeriod) and its salary takes a currency and a pay period too
	// (salary_units.go).
	"phone_number":                  "phone",
	applyform.ManatalNoticePeriodID: "notice_period",
	"expected_salary":               "desired_salary",
}

// PreviewResolverVersion names what Resolve can answer. Bump it in any change that lets
// Resolve answer a field it used to leave to the candidate: cmd/auto-apply then recomputes
// every answer preview still awaiting review (ClaimAutoApplyPreviewBatch), so an entry the
// new resolver fully answers goes out without asking.
const PreviewResolverVersion = 4

// Resolve matches every merged field against the candidate's known answers. A required
// field with no usable answer goes to Unmapped rather than being guessed; an optional one
// is left out of both lists.
//
// hasApprovedCV (Claimed.TailoredCVID != 0) is the one fact that lets a résumé file field
// resolve. Whether that CV can be rendered is Client.Submit's park path, not this
// function's.
//
// facts carries what is known about THIS posting (see Facts); omitted, it is the zero value
// and a question that needs it parks as it always did.
func Resolve(fields []MergedField, answers map[string]string, hasApprovedCV bool, facts ...Facts) Plan {
	var fact Facts
	if len(facts) > 0 {
		fact = facts[0]
	}
	var plan Plan
	for _, f := range fields {
		resolved, reason, ok := resolveOne(f, answers, hasApprovedCV, fact)
		switch {
		case ok:
			plan.Fields = append(plan.Fields, resolved)
		case f.Required:
			plan.Unmapped = append(plan.Unmapped, autoapply.UnmappedField{
				ID: f.ID, Label: f.Label, Required: true, Reason: reason, Options: optionsToPick(f),
			})
		}
		// An optional, unresolved field is neither filled nor reported.
	}
	return plan
}

// labelAnswerKeyFor matches a field's label against a narrow set of semantic categories,
// for custom employer questions whose opaque numeric id (Greenhouse's question_NNNNN)
// never matches by id even when candidateprofile holds the fact.
//
// "Are you authorized to work in [this posting's country]" is NOT a key here: its answer
// needs the country asked about against the candidate's list, which a plain key cannot
// express — resolveWorkAuth (standard_workauth.go) answers it. visa_sponsorship_needed is a
// plain "Yes"/"No" (screeninganswers.Answers.AutofillFields), and a question it does not answer
// as it stands has parked before the keys are read (sponsorshipAnswers).
//
// Enforced, not just observed: the answer bank is a second route to a label, so
// matchBankAnswerKey refuses the same category through answertopic.Recallable.
//
// keywords: ALL must appear (substring, case-insensitive). anyOf: ONE must appear as a
// whole word or phrase, unless the label carries an except term.
var labelAnswerKeyFor = []struct {
	answerKey string
	keywords  []string
	anyOf     []string
	except    []string
}{
	{"visa_sponsorship_needed", sponsorshipKeywords, nil, nil},
	// Ashby asks LinkedIn as a custom question with a random uuid id, so only a label rule
	// matches.
	{"linkedin", nil, []string{"linkedin"}, nil},
	// Desired salary: Greenhouse gives custom questions opaque ids, so only a label rule
	// reaches it.
	//
	// Four specific pairs rather than a bare {"salary"}: that would also match a question
	// about current pay, a different fact (candidate_survey holds it separately) that a desired
	// figure would misreport to the employer.
	//
	// `salary` stays on sensitive.go's list: a model may never draft a figure, but using the
	// one the candidate stored is fine.
	{"desired_salary", []string{"desired", "salary"}, nil, nil},
	{"desired_salary", []string{"desired", "compensation"}, nil, nil},
	{"desired_salary", []string{"salary", "expect"}, nil, nil},
	{"desired_salary", []string{"compensation", "expect"}, nil, nil},
	// Being of age: screening_answers.age_18_or_older holds the answer and forms give it an
	// opaque id. Each rule carries the number 18, which keeps an age RANGE question (a
	// demographic one) out.
	{"age_18_or_older", []string{"at least 18"}, nil, nil},
	{"age_18_or_older", []string{"over the age of 18"}, nil, nil},
	{"age_18_or_older", []string{"18 years of age or older"}, nil, nil},
	{"age_18_or_older", []string{"18 or older"}, nil, nil},
	// Contact facts behind an opaque id, by what the label asks for. Whole words: a substring
	// "phone" would also sit inside "smartphone". Location leaves a PREFERENCE (a preferred or
	// office location, a hub), a subdivision ask and a residency-cum-relocation ask to park.
	{"location", nil, []string{"location", "based", "live"}, []string{"preferred", "office", "hub", "target", "state", "province", "relocat", "resid"}},
	{"phone", nil, []string{"phone", "mobile"}, []string{"area code", "country code"}},
	{"github", nil, []string{"github", "gitlab"}, nil},
	{"portfolio", nil, []string{"portfolio", "website", "personal site"}, nil},
	// A name asked in two halves behind opaque ids, as Ashby forms do when the employer adds a
	// "Last Name" question beside the built-in name field (65 of 3000 sampled, 2026-12-16).
	// Whole phrases. A label naming another part too ("Prénom et nom de famille", "First and
	// middle name") asks for more than this half: it parks.
	{"last_name", nil, lastNamePhrases, slices.Concat([]string{"first", "given", "middle"}, firstNamePhrases, notTheCandidatesName)},
	{"first_name", nil, firstNamePhrases, slices.Concat([]string{"last", "surname", "family", "middle"}, lastNamePhrases, notTheCandidatesName)},
	// A preferred or chosen name is the profile's first name.
	{"first_name", []string{"preferred name"}, nil, nil},
	{"first_name", []string{"preferred first name"}, nil, nil},
	{"first_name", []string{"chosen name"}, nil, nil},
}

var sponsorshipKeywords = []string{"visa", "sponsor"}

// firstNamePhrases and lastNamePhrases are how the forms ask for each half of a name. Each
// rule above also refuses the other's, so a label asking for both halves fills neither.
var (
	firstNamePhrases = []string{"first name", "given name", "vorname", "prénom"}
	lastNamePhrases  = []string{"last name", "surname", "family name", "nachname", "apellido", "apellidos", "sobrenome", "nom de famille"}
)

// notTheCandidatesName are the words that turn a name question into one about some other name:
// a former one, how to say it, or another person's.
var notTheCandidatesName = []string{
	"previous", "former", "other", "maiden", "birth", "pronunc", "pronounc", "phonetic",
	"emergency", "contact", "reference", "referral", "referred", "referrer", "recruiter", "manager", "supervisor",
	"spouse", "partner", "parent", "father", "mother",
}

// freeTextFacts are label-matched facts that are never one of a form's offered options. A
// field with options whose label names one asks ABOUT it ("Do you have a preferred first
// name?" Yes/No) rather than for it, so the fact is not a source for that field.
var freeTextFacts = map[string]bool{"first_name": true, "last_name": true, "phone": true, "github": true, "portfolio": true}

// matchLabelAnswerKey returns the answer key a field's label matches, if any.
func matchLabelAnswerKey(label string) (string, bool) {
	for _, rule := range labelAnswerKeyFor {
		if len(rule.anyOf) > 0 {
			if !containsAnyTerm(label, rule.except) && containsAnyWholePhrase(label, rule.anyOf) {
				return rule.answerKey, true
			}
			continue
		}
		if containsAllTerms(label, rule.keywords) {
			return rule.answerKey, true
		}
	}
	return "", false
}

// containsAllTerms reports whether the label contains EVERY term, case-insensitively.
func containsAllTerms(label string, terms []string) bool {
	return !slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(strings.ToLower(label), term) })
}

// containsAnyWholePhrase reports whether the label carries any of phrases as a whole word or
// phrase. Both sides are folded the same way (lower-case, every non-letter run to one
// space), so "phone" matches "Phone number" and "phone-number" but not "smartphone", and
// "personal site" matches "Personal site / blog".
func containsAnyWholePhrase(label string, phrases []string) bool {
	padded := " " + phraseFold(label) + " "
	for _, p := range phrases {
		if strings.Contains(padded, " "+phraseFold(p)+" ") {
			return true
		}
	}
	return false
}

// phraseFold lower-cases text and collapses every non-letter run to a single space.
func phraseFold(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }), " ")
}

// bankAnswerKeyPrefix namespaces banked answers inside the same map the deterministic
// facts use (a banked answer is an answer; the resolver need not know the source). The
// prefix avoids collisions: a topic is a folded question and can be any text, even "email".
//
// Must match the literal Profile.FieldsWithBankedAnswers() writes in
// internal/api/candidateprofile; plain Fields() carries none, so the bank reaches an
// application form and nothing else. They cannot share a constant (candidateprofile
// importing this package would invert the layering), so only the two comments tie them.
const bankAnswerKeyPrefix = "topic:"

// matchBankAnswerKey returns the answers-map key a field's question is banked under, if it
// can be keyed. Checked after the id and label rules: those are typed, validated facts and
// the bank is free text, so two sources must resolve the same way every time.
//
// It keys on questionText (reconcile.go), not the raw Label, because that is the text the
// answer was banked under.
//
// A work-authorization question is refused whatever the bank holds: the answer depends on
// THIS posting's country (see labelAnswerKeyFor) and one topic covers every posting worded
// that way. See answertopic.Recallable.
func matchBankAnswerKey(f MergedField) (string, bool) {
	question := questionText(f)
	if !answertopic.Recallable(question) {
		return "", false
	}
	topic, ok := answertopic.Of(question)
	if !ok {
		return "", false
	}
	return bankAnswerKeyPrefix + topic, true
}

// resolveOne resolves a single field's answer. A Multi field (checkbox group) matches at
// most ONE option's value: AnswerSource supplies only single-value facts today (see
// runner.go), so there is never a second candidate value.
func resolveOne(f MergedField, answers map[string]string, hasApprovedCV bool, facts Facts) (ResolvedField, string, bool) {
	if f.Kind == "file" {
		// Other file fields (a cover letter) have no artifact plumbing. The résumé resolves once
		// the entry has an approved tailored CV; Value stays empty here and Client.Submit sets it
		// after rendering, so resolution only decides whether the field can be filled.
		if isResumeField(f) && hasApprovedCV {
			return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi}, "", true
		}
		if isResumeField(f) {
			return ResolvedField{}, "no approved tailored CV for this attempt", false
		}
		return ResolvedField{}, "file uploads other than the résumé are not resolved by this package", false
	}

	if resolved, stated, ok := postingAnswer(f, answers, facts); stated {
		if !ok {
			return ResolvedField{}, "the candidate's answer for this posting is not one of the form's choices", false
		}
		return resolved, "", true
	}

	// Before the keyed sources: a consent's value is whichever option agrees, which
	// matchOption cannot find from a stored "yes" when the form words it "I acknowledge". An
	// ungranted consent falls through to the bank like any question.
	if resolved, ok := resolvePrivacyConsent(f, answers); ok {
		return resolved, "", true
	}

	// Before the keyed sources: each of these decides from the label and a structured fact.
	// When the label is one of theirs and no fact answers it, the question PARKS here rather
	// than falling through: the answer bank and the drafter must not supply what these
	// declined to (a demographic value, an authorization for a country nothing here knows, a
	// relocation "Yes" the candidate never stated).
	if resolved, park, ok := resolveStandard(f, answers, facts); ok || park != "" {
		return resolved, park, ok
	}

	keys := answerKeysFor(f)
	if len(keys) == 0 {
		return ResolvedField{}, fmt.Sprintf("no known answer source for %q", f.ID), false
	}
	value, stated := firstStated(answers, withSalaryUnits(f, answers, withoutOtherPayPeriods(f, answers, keys)))
	if !stated {
		// Named after the most specific key; the others were tried and are empty too.
		return ResolvedField{}, fmt.Sprintf("candidate has not stated %q", keys[0]), false
	}
	if reason, ok := salaryUnitsStated(f, value); !ok {
		return ResolvedField{}, reason, false
	}

	platformValue, matched := matchOption(f, value)
	if !matched {
		platformValue, matched = matchNoticePeriod(f, value)
	}
	if !matched {
		return ResolvedField{}, fmt.Sprintf("answer %q matches none of this field's offered options", value), false
	}
	return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: platformValue}, "", true
}

// answerKeysFor returns every answers-map key this field may be answered from, most
// specific first: its id, the narrow label rules, then the answer bank.
//
// A list resolved by firstStated rather than the first matching rule's key: a rule can
// match a fact the candidate has not stated ("Compensation expectations" matches the
// desired_salary rule), and the bank must still be consulted then. A typed fact still wins
// wherever it answers the question.
func answerKeysFor(f MergedField) []string {
	var keys []string
	add := func(key string) {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	labelKey, labelMatched := matchLabelAnswerKey(f.Label)
	bankKey, banked := matchBankAnswerKey(f)
	// A name half is the profile's full name split at its first space (candidateprofile's
	// splitName): "Juan Carlos de la Vega" has the surname "Carlos de la Vega". The candidate
	// never typed it, so what they banked for this same question goes before it.
	if banked && labelMatched && (labelKey == "first_name" || labelKey == "last_name") {
		add(bankKey)
	}
	if key, ok := answerKeyFor[f.ID]; ok {
		// A built-in full-name field the employer relabelled as a first name (Ashby's
		// _systemfield_name as "First Name", 80 of 3000 sampled forms): such a form asks the
		// last name as a question of its own, so the full name here would repeat the surname.
		// The full name stays the fallback where no first name is stated.
		if key == "full_name" && labelMatched && labelKey == "first_name" {
			add(labelKey)
		}
		add(key)
	}
	// An opaque id (a custom question): match its label against the known categories. An id
	// match is more trustworthy and is never shadowed by this.
	if labelMatched && (len(f.Options) == 0 || !freeTextFacts[labelKey]) {
		add(labelKey)
	}
	// The bank: an answer given to this same question earlier. Last, so a typed fact always
	// wins (see matchBankAnswerKey).
	if banked {
		add(bankKey)
	}
	return keys
}

// firstStated returns the value of the first key the candidate has stated. A blank value
// counts as unstated, as answerbank refuses to store one.
func firstStated(answers map[string]string, keys []string) (string, bool) {
	for _, key := range keys {
		if value := strings.TrimSpace(answers[key]); value != "" {
			return value, true
		}
	}
	return "", false
}

// withoutOtherPayPeriods drops, for a salary question naming a pay period, every key whose
// figure names only other ones: "5000 USD/month" must not answer "expected yearly salary".
// A figure naming no period is kept.
func withoutOtherPayPeriods(f MergedField, answers map[string]string, keys []string) []string {
	asked := payPeriods(f.Label)
	if len(asked) == 0 || !isSalaryQuestion(f.Label, keys) {
		return keys
	}
	return slices.DeleteFunc(slices.Clone(keys), func(key string) bool {
		stated := payPeriods(answers[key])
		return len(stated) > 0 && !slices.ContainsFunc(stated, func(p string) bool { return slices.Contains(asked, p) })
	})
}

// isSalaryQuestion reports whether a field asks for pay, by the salary rule or its wording:
// a bank-only phrasing ("annual salary requirements") reaches no rule.
func isSalaryQuestion(label string, keys []string) bool {
	label = strings.ToLower(label)
	return slices.Contains(keys, "desired_salary") || strings.Contains(label, "salary") || strings.Contains(label, "compensation")
}

// payPeriodWords maps a word to the pay period it names; "day" matches the profile's
// salary periods (formatDesiredSalary writes "500 USD/day").
var payPeriodWords = map[string]string{
	"year": "year", "years": "year", "yearly": "year", "annual": "year", "annually": "year", "annum": "year", "yr": "year",
	"month": "month", "months": "month", "monthly": "month", "mo": "month",
	"week": "week", "weekly": "week", "wk": "week",
	"day": "day", "daily": "day",
	"hour": "hour", "hourly": "hour", "hr": "hour",
}

// payPeriods returns every pay period text names, once each.
func payPeriods(text string) []string {
	var periods []string
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if period, ok := payPeriodWords[word]; ok && !slices.Contains(periods, period) {
			periods = append(periods, period)
		}
	}
	return periods
}

// resumeLabelWords are what a résumé upload is called in the languages employers label
// forms in; English-only matching parked an Ashby field labelled "Резюме".
var resumeLabelWords = []string{"resume", "résumé", "резюме", "cv", "lebenslauf", "currículum", "curriculum"}

// isResumeField reports whether a file upload is the résumé, the one file this package can
// produce: by its id (applyform.IsResumeID) or, where the id says nothing, by a résumé word in
// its label. Not a catch-all: treating a cover letter or portfolio as the résumé would upload
// the CV into it.
func isResumeField(f MergedField) bool {
	// By id first, from the list OJCP reads too: what it tells agents is submittable must be
	// what this package uploads into.
	if applyform.IsResumeID(f.ID) {
		return true
	}
	// Word-bounded: "cv" is two letters that turn up inside ordinary words, and the label is
	// free text.
	for _, w := range strings.FieldsFunc(strings.ToLower(f.Label), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if slices.Contains(resumeLabelWords, w) {
			return true
		}
	}
	return false
}

// isCoverLetterTextField reports whether a free-text field asks for a cover letter, the
// free-text sibling of the file field "cover_letter" ("cover_letter_text" in
// applyform/display.go). The label check is a PREFIX match: the answer is the full letter
// used verbatim, so a substring would also fire on "If you don't have a cover letter,
// explain why". A real field's label opens with the words.
func isCoverLetterTextField(f MergedField) bool {
	if strings.EqualFold(strings.TrimSpace(f.ID), "cover_letter_text") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(f.Label)), "cover letter")
}

// matchOption resolves free text against a field's offered options, returning the platform
// value (not the label) of the option it matches case-insensitively. A field with no
// options takes the text verbatim. Shared by resolveOne and ResolveWithDrafting: an answer
// never uses an option the platform did not offer.
func matchOption(f MergedField, text string) (value string, ok bool) {
	text = strings.TrimSpace(text)
	if len(f.Options) == 0 {
		return text, true
	}
	for _, opt := range f.Options {
		if strings.EqualFold(strings.TrimSpace(opt.Label), text) {
			return opt.Value, true
		}
	}
	return "", false
}

// noticePeriodDays reads a notice period stated as a number of days, the shape the profile
// stores it in ("30 days", screeninganswers.Answers.AutofillFields).
var noticePeriodDays = regexp.MustCompile(`(?i)^\s*([0-9]+)\s*days?\s*$`)

// matchNoticePeriod matches a notice period of N days onto Manatal's notice-period select by
// the duration it submits (applyform.ManatalNoticePeriodValue): "0 days" is the option
// labelled "Immediately", which matchOption's label match cannot see. A count the select
// does not offer (14 days) matches nothing and parks — rounding would state another notice.
func matchNoticePeriod(f MergedField, text string) (string, bool) {
	if f.ID != applyform.ManatalNoticePeriodID {
		return "", false
	}
	m := noticePeriodDays.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	days, err := strconv.Atoi(m[1])
	if err != nil {
		return "", false
	}
	want := applyform.ManatalNoticePeriodValue(days)
	for _, opt := range f.Options {
		if opt.Value == want {
			return want, true
		}
	}
	return "", false
}
