// Package skilltag derives a job's technology tags deterministically from its
// free-text (HTML) description.
//
// Like internal/dict/location, it is a curated dictionary, not an extractor: it
// resolves a known vocabulary of languages, frameworks, datastores, and infra by
// alias, and emits nothing for anything it cannot resolve (it never guesses). No
// fuzzy or semantic matching — recall grows by curating the dictionary, not by
// similarity. Tokens are lowercase slugs (go, postgresql, react, kubernetes), the
// same shape the enrichment contract's skills field uses, so the parser and the
// LLM payload speak one vocabulary and union cleanly at read time.
//
// Two resolution rules keep exact matching robust:
//   - Separator-insensitive phrases: a multi-word alias matches its hyphenated,
//     underscored, and spaced forms alike ("distributed-systems" ==
//     "distributed systems"), without collapsing the text — so boundary guards
//     that keep "objective-c" from leaking a bare "c" are preserved.
//   - Case-preserving acronyms: an UPPERCASE acronym resolves while its ambiguous
//     lowercase form does not (ML → machine-learning; ml stays millilitre). A
//     shared tier applies to all text; a résumé-scoped tier (WithResumeAcronyms,
//     e.g. RAG) applies only to résumés so it never tags job facets ("RAG status").
package skilltag

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/strelov1/freehire/internal/dict/wordmatch"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// wordTokenRE splits normalized text into bare alphanumeric tokens for the word
// pass. Punctuated terms (c++, node.js) are handled separately by the phrase pass.
//
// The class is Unicode, not [a-z0-9], even though every alias it is looked up
// against is ASCII: an ASCII-only class ends a token at the first accented letter,
// so an inflected foreign word DECOMPOSES into ASCII fragments and a fragment can
// be an alias — Hungarian "elkészítése" tokenized to elk/sz/t/se and tagged ELK.
// Widening the class only ever makes a token longer, so it removes fragment
// matches and can never lose a term the text really states.
var wordTokenRE = regexp.MustCompile(`[\p{L}\p{N}]+`)

// sepRE matches a run of the word-joiners '-'/'_' and whitespace. It is used to
// split a multi-word alias into its segments; the text itself is NOT rewritten, so
// the punctuation that is part of a canonical token (., #, +, /) and the boundary
// guards (a leading '-' is not a word start) are preserved.
var sepRE = regexp.MustCompile(`[-_\s]+`)

const codingAssistant = `(?i:\b(?:claude(?:\s+code)?|github\s+copilot|codex|windsurf)\b)`
const toolListSeparator = `[\s,、，・/&]+(?:(?i:and|or)\s+)?`

// besideAnotherCodingTool is the context a bare "Cursor" needs: named in a list with another
// AI coding tool, on either side.
var besideAnotherCodingTool = regexp.MustCompile(codingAssistant + toolListSeparator + `\bCursor\b|\bCursor\b` + toolListSeparator + codingAssistant)

const automationTool = `(?i:\b(?:zapier|n8n|integromat|gohighlevel|go\s+high\s*level|highlevel\s+crm|airtable|pipedream|workato|power\s+automate)\b)`

// automationListSeparator is toolListSeparator without the bare space: "Zapier Make sure" is
// two sentences that an inline tag joined, not a list. A line break is a boundary: stripMarkup
// turns a list item's tags into one, and structured skill lists are joined with it.
const automationListSeparator = `(?:\s*[,、，・/&;]\s*(?:(?i:and|or)\s+)?|\s+(?i:and|or)\s+|[ \t]*\n\s*)`

// makeItemEnd closes "Make" as a list item, so a capitalised verb after a tool ("Zapier, Make
// sure …") is not read as the product. A conjunction closes it only when another name follows
// ("Make or n8n", "Make and HubSpot"): "Zapier, Make and test flows" is the verb.
const makeItemEnd = `(?:\s*[,、，・/&;:)]|\s+(?i:and|or)\s+(?:\p{Lu}|` + automationTool + `)|\.(?:\s|$)|[ \t]*\n|\s*$)`

// besideAnotherAutomationTool is the context a bare "Make" needs: the capitalised name as an
// item in a list with another no-code automation tool ("Zapier, Make or n8n"), on either side.
var besideAnotherAutomationTool = regexp.MustCompile(automationTool + automationListSeparator + `\bMake` + makeItemEnd + `|\bMake` + automationListSeparator + automationTool)

// currencyCodes are the ISO 4217 codes a skill alias also spells: PHP is the
// Philippine peso, CAD the Canadian dollar. A posting quoting pay as
// "PHP 42,600-54,200/month" names money, not the language (freehire#4980), and a
// false php/cad also corroborates the gated broad tags (crm), so a support posting
// read as technical. Only colliding codes are listed — stripping any other code
// changes nothing — and TestCurrencyCodesCoverEveryAliasCollision fails when a new
// alias collides with one that is missing.
var currencyCodes = []string{"cad", "php"}

// currencyAmountRE finds a currency code written next to a number, either way round,
// with an optional pay period after it. Whether the number is MONEY is decided by
// isMoneyAmount, because "PHP 8" and "Laravel 10 PHP 8.2" are the same shape as
// "PHP 42,600" and name the language.
var currencyAmountRE = func() *regexp.Regexp {
	const (
		bound  = `[$₱€£]?\d[\d.,]*(?:\s?k\b)?`
		amount = bound + `(?:` + amountRangeSep + bound + `)?`
		period = `(?:\s?/\s?|\s(?:per|an?|each)\s)(?:hour|hr|h|month|mo|year|yr|annum|week|wk|day)\b` +
			`|\s(?:hourly|monthly|yearly|annually|weekly|daily)\b`
	)
	code := `(?:` + strings.Join(currencyCodes, "|") + `)`
	return regexp.MustCompile(`(?i)(?:\b` + code + `\s?(` + amount + `)|(` + amount + `)\s?` + code + `\b)(` + period + `)?`)
}()

// amountRangeSep joins the two bounds of a range: "42,600-54,200", "20 to 25".
const amountRangeSep = `\s?(?:-|–|—|to)\s?`

// amountRangeRE splits an amount into its bounds.
var amountRangeRE = regexp.MustCompile(`(?i)` + amountRangeSep)

// stripCurrencyAmounts blanks every currency code that sits beside a money amount,
// together with the amount. A candidate that is not money ("10 PHP" in
// "Laravel 10 PHP 42,600/month") resumes the search one rune later rather than past
// itself, so it cannot swallow the price that follows it.
func stripCurrencyAmounts(text string) string {
	// Most descriptions never write a colliding code, and looking for the bare code
	// is far cheaper than the full pattern.
	lower := strings.ToLower(text)
	if !slices.ContainsFunc(currencyCodes, func(code string) bool { return strings.Contains(lower, code) }) {
		return text
	}
	var b strings.Builder
	last, pos := 0, 0
	for pos < len(text) {
		m := currencyAmountRE.FindStringSubmatchIndex(text[pos:])
		if m == nil {
			break
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += pos
			}
		}
		at := 4 // the amount-first alternative
		if m[2] >= 0 {
			at = 2
		}
		amount := text[m[at]:m[at+1]]
		// The match must start a token, or "v8 PHP" reads the 8 as a price; checked
		// against the whole text because the slice has lost what precedes it.
		prev, _ := utf8.DecodeLastRuneInString(text[:m[0]])
		startsToken := m[0] == 0 || (!unicode.IsLetter(prev) && !unicode.IsDigit(prev))
		if !startsToken || !isMoneyAmount(amount, m[6] >= 0) {
			_, size := utf8.DecodeRuneInString(text[m[0]:])
			pos = m[0] + size
			continue
		}
		b.WriteString(text[last:m[0]])
		b.WriteByte(' ')
		last, pos = m[1], m[1]
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

// isMoneyAmount reports whether an amount written beside a currency code is a price
// rather than a version number. A pay period settles it outright; otherwise one bound
// must look like money (moneyBound), or a range must span a two-digit number — a
// version range is "7.4-8.3", a pay range "20-25" or "5.50-7.00".
func isMoneyAmount(amount string, hasPeriod bool) bool {
	if hasPeriod {
		return true
	}
	bounds := amountRangeRE.Split(amount, -1)
	for _, bound := range bounds {
		intDigits, money := moneyBound(bound)
		if money || (len(bounds) > 1 && intDigits >= 2) {
			return true
		}
	}
	return false
}

// moneyBound reads one bound of an amount and reports how many integer digits it has
// and whether it reads as money on its own: a currency sign, a "k" suffix, four or
// more integer digits ("42,600", "1.234"), or exactly two decimals ("5.50"). A
// separator followed by three digits groups thousands; any other one starts the
// fraction, so "8.2" is a one-digit number with one decimal, i.e. a version. A bare
// year ("SolidWorks 2024 CAD") is four digits too, so 19xx/20xx written without a
// separator is not money on its own.
func moneyBound(bound string) (intDigits int, money bool) {
	bound = strings.TrimRight(bound, ".,")
	if strings.ContainsAny(bound, "$₱€£") || strings.HasSuffix(strings.ToLower(bound), "k") {
		return 0, true
	}
	intPart, frac := bound, ""
	if i := strings.LastIndexAny(bound, ".,"); i >= 0 && len(bound)-i-1 != 3 {
		intPart, frac = bound[:i], bound[i+1:]
	}
	for _, r := range intPart {
		if unicode.IsDigit(r) {
			intDigits++
		}
	}
	year := len(bound) == 4 && (strings.HasPrefix(bound, "19") || strings.HasPrefix(bound, "20"))
	return intDigits, (intDigits >= 4 && !year) || len(frac) == 2
}

// normalize strips markup (see stripMarkup), lowercases the text, and trims.
// Separators are deliberately left intact — the phrase matcher makes
// '-'/'_'/space equivalent inside multi-word terms without losing the boundary
// information that keeps "objective-c" from leaking a bare "c".
func normalize(text string) string {
	return strings.TrimSpace(strings.ToLower(stripMarkup(text)))
}

// phraseMatcher resolves one phrase alias against normalized text. A multi-word
// alias compiles to a regex whose inter-segment separators match any run of
// '-'/'_'/whitespace, so "distributed-systems", "distributed_systems", and
// "distributed systems" all resolve to one canonical; a single-token alias
// (c++, node.js, ci/cd) keeps the cheaper substring path.
type phraseMatcher struct {
	canonical string
	re        *regexp.Regexp // multi-segment alias; nil for a single token
	token     string         // single-token alias (used when re == nil)
}

// matches reports whether the alias occurs in norm as a standalone term. Regex
// hits are boundary-checked with the same TechTermBoundary rule as the substring
// path, so a leading '-' (e.g. the "c" in "objective-c") is not a word start.
func (m phraseMatcher) matches(norm string) bool {
	if m.re == nil {
		return wordmatch.Contains(norm, m.token, wordmatch.TechTermBoundary)
	}
	for _, loc := range m.re.FindAllStringIndex(norm, -1) {
		if wordmatch.TechTermBoundary(norm, loc[0], loc[1]) {
			return true
		}
	}
	return false
}

// compilePhraseMatcher turns one lowercase alias into its matcher: a multi-word alias
// (split on '-'/'_'/space) becomes a separator-insensitive regex; a single token stays a
// substring match. Only the match key is transformed — the canonical is unchanged.
func compilePhraseMatcher(canonical, alias string) phraseMatcher {
	segs := nonEmpty(sepRE.Split(alias, -1))
	if len(segs) <= 1 {
		return phraseMatcher{canonical: canonical, token: alias}
	}
	quoted := make([]string, len(segs))
	for i, s := range segs {
		quoted[i] = regexp.QuoteMeta(s)
	}
	return phraseMatcher{canonical: canonical, re: regexp.MustCompile(strings.Join(quoted, `[-_\s]+`))}
}

// phraseMatchers compiles phraseAliases once at startup.
var phraseMatchers = compilePhraseMatchers(phraseAliases)

func compilePhraseMatchers(aliases []phraseAlias) []phraseMatcher {
	out := make([]phraseMatcher, 0, len(aliases))
	for _, p := range aliases {
		out = append(out, compilePhraseMatcher(p.canonical, strings.ToLower(p.alias)))
	}
	return out
}

// nonEmpty drops empty segments (a leading/trailing separator splits to "").
func nonEmpty(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// wordTokens returns the alphanumeric tokens of already-normalized text, in order.
func wordTokens(norm string) []string {
	return wordTokenRE.FindAllString(norm, -1)
}

// Option configures a Parse or Canonicalize call. The zero set is job-safe (default).
type Option func(*options)

type options struct {
	resumeAcronyms  bool
	acronymCategory string
	skillList       bool
	jobTitle        string
}

// WithJobTitle also checks the title for language-work phrases.
func WithJobTitle(title string) Option {
	return func(o *options) { o.jobTitle = title }
}

// WithResumeAcronyms enables the résumé-scoped acronym tier (resumeAcronyms, e.g.
// RAG) for a Parse or Canonicalize call. Job/vacancy callers omit it so those
// acronyms never tag job facets; a caller resolving a candidate's own asserted
// skills (handler.ExtractResumeProfile, an experience atom's Skills/Stack, a
// profile's claimed skills) sets it.
func WithResumeAcronyms() Option {
	return func(o *options) { o.resumeAcronyms = true }
}

// WithAcronymCategory enables the category-scoped acronym tier
// (categoryScopedAcronyms, e.g. RAG) for a Parse call, resolving an acronym
// only when category is on that acronym's own allow-list. The job ingest path
// (internal/job/jobderive) passes the job's already-resolved category; every other
// caller omits it, so the tier stays off by default.
func WithAcronymCategory(category string) Option {
	return func(o *options) { o.acronymCategory = category }
}

// WithSkillList tells a Parse call that the text is a list of skill names — a CV's
// Skills section, an aggregator's structured skill tags — rather than prose. It turns
// off the proper-noun capital rule (properNounWords): a list carries no English verb
// for "react" to be, so a lowercase "react, typescript" names the framework. The
// corroboration rule still applies.
func WithSkillList() Option {
	return func(o *options) { o.skillList = true }
}

// dddAreaCodeRE matches "DDD" written as a Brazilian telephone area code ("DDD 11", "DDD (21)"),
// on one line: "DDD\n12-factor apps" is the method.
var dddAreaCodeRE = regexp.MustCompile(`\bDDD:?[ \t]*\(?\d{2}\b`)

// phraseGate is the condition a phrase canonical matches under. Each field is optional; a
// canonical with no entry in phraseGates always matches.
type phraseGate struct {
	// excludes erases its matches from the normalized text before the phrase is read: the
	// phrases that spell one of the canonical's aliases and name another thing.
	excludes *regexp.Regexp
	// requiresContext must also hold on that text for the phrase to count.
	requiresContext func(string) bool
	// allowedCategories satisfies the gate for a call whose WithAcronymCategory is on the
	// list, standing in for requiresContext there. The same allow-list notion
	// categoryScopedAcronyms uses.
	allowedCategories map[string]bool
}

// phraseGates is the per-canonical condition a phrase resolves under, keyed by canonical so the
// dictionary entry stays a plain {alias, canonical} pair. Every canonical here must be one some
// phrase alias emits (a gate on nothing would be a typo that silently never fires).
var phraseGates = map[string]phraseGate{
	// A site reliability engineer is no equipment reliability engineer: the site-reliability
	// phrase is erased, and what remains counts only in an industrial category or beside the
	// equipment qualification.
	"reliability-engineering": {
		excludes:          siteReliabilityEngineeringRE,
		requiresContext:   equipmentReliabilityEngineering.matches,
		allowedCategories: industrialMaintenanceCategories,
	},
	// An ITIL change request is no organisational change, an API's service design no
	// service-design practice, and so on: each is erased before its canonical is read.
	"change-management":      {excludes: itilChangeManagementRE},
	"service-design":         {excludes: engineeringServiceDesignRE},
	"learning-design":        {excludes: machineLearningMethodRE},
	"learning-strategy":      {excludes: machineLearningMethodRE},
	"learning-analytics":     {excludes: machineLearningMethodRE},
	"training-evaluation":    {excludes: machineLearningMethodRE},
	"facilitation":           {excludes: paymentFacilitatorRE},
	"leadership-development": {excludes: leadershipDevelopmentPerkRE},
	"sound-design":           {excludes: adjectiveSoundDesignRE, requiresContext: audioDesignContextRE.MatchString},
	"system-design":          {excludes: brandSystemDesignRE, requiresContext: softwareDesignContextRE.MatchString},
	"solid-principles":       {requiresContext: softwareDesignContextRE.MatchString},
	// Also a fire drill and a warehouse exercise: "incident response" is the technical
	// discipline only beside a security context.
	"incident-response": {requiresContext: incidentResponseContextRE.MatchString},
	// Fixed company phrases, each erased before its canonical is read (finance.go).
	"fraud-prevention": {excludes: fraudNoticeRE},
	"capital-markets":  {excludes: capitalMarketsMottoRE},
	"underwriting":     {excludes: drivingRecordRE},
}

// Separators are any run of space, hyphen or underscore: markup and line breaks reach this
// text as whitespace, and normalize keeps them as they came.
var incidentResponseContextRE = regexp.MustCompile(`\b(?:cyber[-_\s]*security|(?:cyber|security)[-_\s]+incident[-_\s]+response|information[-_\s]+security|security[-_\s]+operations|infosec|threat[-_\s]+hunting|siem|csoc)\b`)

// Parse scans free text and returns the curated canonical skill slugs it contains,
// sorted and deduplicated. Returns nil when nothing resolves. It runs three passes
// that union into a set: a case-preserving acronym pass over the HTML-stripped
// original-case text (shared tier always, résumé tier when opted in), then a phrase
// pass (separator-insensitive) and a word pass over the lowercased, normalized text.
//
// Matches split into two tiers. A "strong" match is any acronym, any phrase, or an
// unambiguous word alias; it always tags. A "weak" match is a word alias listed in
// ambiguousWords (react/swift/spring/networking/…) — an English word that doubles
// as a tech name — and it tags ONLY when the text also carries at least one strong
// match (corroboration). So "must react to changes" on a non-tech post drops react,
// while "React and TypeScript" keeps it. The proper-noun subset (properNounWords)
// must also be written with a leading capital somewhere in the text, because a
// non-tech post that names Zendesk still says "react quickly" in lowercase. Unambiguous forms (reactjs, "react native",
// "spring boot") stay strong, so a genuinely-named stack never needs corroboration.
func Parse(text string, opts ...Option) []string {
	var o options
	for _, fn := range opts {
		fn(&o)
	}
	strong := map[string]struct{}{}
	weak := map[string]struct{}{}
	// Emitted unconditionally, but NOT counted as corroboration. A discipline phrase
	// is certain enough to tag on its own, yet it is a concept rather than a named
	// technology, so it cannot vouch for the gated single-word canonicals.
	standalone := map[string]struct{}{}

	// Acronym pass: case-sensitive whole-word match over case-preserved text, so an
	// UPPERCASE acronym resolves while its ambiguous lowercase form does not. It takes
	// the plain word boundary rather than TechTermBoundary because an acronym surface
	// carries no punctuation, so the dotted/hyphenated-suffix guard has nothing to
	// protect here.
	cased := stripMarkup(text)
	for _, p := range casedContextPhrases {
		// A capital is a fact here, not a preference: "cursor" lowercase is the pointer.
		if strings.Contains(cased, p.surface) && p.requiresContext.MatchString(cased) {
			strong[p.canonical] = struct{}{}
		}
	}
	matchAcronyms(cased, sharedAcronyms, strong, standalone)
	// The interbank network SWIFT is hidden from the word pass, which knows only the programming
	// language of that name.
	wordCased, network := maskInterbankSwift(cased)
	if network {
		addCanonical("payment-systems", strong, standalone)
	}
	if o.resumeAcronyms {
		matchAcronyms(cased, resumeAcronyms, strong, standalone)
	}
	// Inlined rather than routed through matchAcronyms: its map value is a bare
	// canonical string, but a categoryScopedAcronym also carries the allow-list
	// matchAcronyms has no way to consult.
	if o.acronymCategory != "" {
		// "DDD 11" is a Brazilian telephone area code, not domain-driven design.
		scoped := dddAreaCodeRE.ReplaceAllString(cased, " ")
		for surface, ca := range categoryScopedAcronyms {
			if ca.allowedCategories[o.acronymCategory] && wordmatch.Contains(scoped, surface, wordmatch.UnicodeBoundary) {
				addCanonical(ca.canonical, strong, standalone)
			}
		}
	}

	norm := normalize(maskIndustrialAPI(text))
	if o.jobTitle != "" {
		tagLanguageWorkTitle(o.jobTitle, standalone)
	}
	for _, m := range phraseMatchers {
		// A gated canonical (phraseGates): its excluded occurrences are erased, and the
		// remaining match counts only when the call's category is allowed or the required
		// context is present.
		phraseText := norm
		gate, gated := phraseGates[m.canonical]
		if gated && gate.excludes != nil {
			phraseText = gate.excludes.ReplaceAllString(norm, " ")
		}
		if !m.matches(phraseText) {
			continue
		}
		if gated && gate.requiresContext != nil && !gate.allowedCategories[o.acronymCategory] &&
			!gate.requiresContext(phraseText) {
			continue
		}
		addCanonical(m.canonical, strong, standalone)
	}
	// Whether a proper-noun word is written only in lowercase, decided once per word
	// however often it recurs.
	lowercaseOnly := map[string]bool{}
	wordNorm := norm
	if network {
		wordNorm = normalize(maskIndustrialAPI(wordCased))
	}
	for _, tok := range wordTokens(wordNorm) {
		if c, ok := wordAliases[tok]; ok {
			if ambiguousWords[tok] {
				if properNounWords[tok] && !o.skillList {
					lower, seen := lowercaseOnly[tok]
					if !seen {
						lower = !writtenCapitalized(wordCased, tok)
						lowercaseOnly[tok] = lower
					}
					if lower {
						continue
					}
				}
				weak[c] = struct{}{}
			} else {
				addCanonical(c, strong, standalone)
			}
		}
	}
	// A weak (ambiguous-word) match survives only when corroborated by a strong tech
	// token in the same text; alone it is English-word noise and is dropped. The
	// standalone set is added afterwards, so it can never act as that corroborator.
	if len(strong) > 0 {
		for c := range weak {
			strong[c] = struct{}{}
		}
	}
	for c := range standalone {
		strong[c] = struct{}{}
	}
	return slices.Sorted(maps.Keys(strong))
}

// writtenCapitalized reports whether the case-preserved text carries word as a
// standalone token with a leading capital — Title case ("React") or all caps
// ("REACT"). word is a lowercase ASCII properNounWords key.
func writtenCapitalized(cased, word string) bool {
	title := strings.ToUpper(word[:1]) + word[1:]
	return wordmatch.Contains(cased, title, wordmatch.UnicodeBoundary) ||
		wordmatch.Contains(cased, strings.ToUpper(word), wordmatch.UnicodeBoundary)
}

// addCanonical files a match that needs no corroboration. A canonical that names a discipline
// rather than a technology goes to standalone: it tags itself but must not rescue the gated
// single-word canonicals, since "AI-powered content marketing" describes the prose, not an AI
// requirement.
func addCanonical(canonical string, strong, standalone map[string]struct{}) {
	if nonCorroboratingPhrases[canonical] {
		standalone[canonical] = struct{}{}
	} else {
		strong[canonical] = struct{}{}
	}
}

// matchAcronyms adds the canonical of each acronym whose exact surface form occurs
// as a standalone token in cased (case-preserved) text.
func matchAcronyms(cased string, acronyms map[string]string, set, standalone map[string]struct{}) {
	for surface, canonical := range acronyms {
		if wordmatch.Contains(cased, surface, wordmatch.UnicodeBoundary) {
			addCanonical(canonical, set, standalone)
		}
	}
}
