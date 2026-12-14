package jobfacts

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/strelov1/freehire/internal/job/reqextract"
	"github.com/strelov1/freehire/internal/platform/htmltext"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// experienceCap bounds a parsed years value; anything larger is hyperbole or a
// mis-parse (a stray age/date), not a real experience requirement.
const experienceCap = 50

// ageNoise strips "years of age" / "years old" so an age requirement is not read
// as an experience requirement.
var ageNoise = regexp.MustCompile(`\d{1,2}\s*\+?\s*years?\s*(?:of age|old)`)

const (
	// hs matches horizontal whitespace only so employer-age patterns never bridge
	// across a line break or HTML block boundary (e.g. a heading ending in "our team"
	// followed by an imperative instruction "Have 5+ years of experience").
	hs               = `[ \t]+`
	employerQual     = `(?:(?:over|more` + hs + `than|nearly|almost)` + hs + `)?`
	durationQual     = `(?:(?:over|more` + hs + `than|nearly|almost|about|around|the` + hs + `past|the` + hs + `last|last)` + hs + `)?`
	employerYears    = `\d{1,2}(?:[ \t]*(?:-|–|to)[ \t]*\d{1,2})?[ \t]*\+?[ \t]*(?:years?|yrs?)`
	employerSingular = `(?:our` + hs + `(?:company|team)|the` + hs + `(?:company|employer))`
	employerActivity = `(?:built|made|led|run|grown|sold|shipped|solved|invested|operated|served|delivered|developed|helped|worked|provided|created|designed|produced|manufactured|supplied|supported|partnered|trusted|pioneered|specialized|specialised|focused|innovated|thrived|succeeded|existed|competed|collaborated|expanded|scaled|transformed|powered|advised|consulted|maintained|managed|protected|secured|connected|enabled|empowered|shaped|crafted|engineered|architected|perfected|established|backed|driven|remained|stayed|continued|flourished|prospered|excelled)`
)

// Employer-age matchers mask only years attributed to the employer. Keep the object
// of "we have" adjacent, since "we have an opening for a developer with 5 years"
// describes the candidate. Subject-verb number stays aligned and whitespace stays on
// one line so imperative instructions ("Join our team\nHave 5+ years") survive.
// Durations use a curated activity list rather than a wildcard participle so hiring
// requirements ("we have asked for 5+ years") survive, and introductory figures require
// a clause start so "for candidates with 5+ years of experience, we offer..." survives.
var (
	reEmployerCompany = regexp.MustCompile(`\bcompany` + hs + `(?:with|of|having)` + hs + employerQual + employerYears + `\b`)

	reEmployerPossession = regexp.MustCompile(`\b(?:we` + hs + `(?:have|had|boast|bring|offer|provide)|` +
		employerSingular + hs + `(?:has|had|boasts|brings|offers|provides))` + hs +
		employerQual + employerYears + `\b`)

	reEmployerDuration = regexp.MustCompile(`\b(?:we(?:['’]ve|` + hs + `(?:have|had))|` +
		employerSingular + hs + `(?:has|had))` + hs +
		`(?:been|` + employerActivity + `)(?:` + hs + `[a-z][a-z0-9'-]*){0,6}` + hs +
		`for` + hs + durationQual + employerYears + `\b`)

	reEmployerIntro = regexp.MustCompile(`\bwith` + hs + employerQual + employerYears + hs +
		`of` + hs + `(?:(?:industry|combined|market|proven|domain)` + hs + `)?experience,` + hs +
		`(?:we` + hs + `(?:help|build|develop|deliver|provide|serve|offer)|` +
		employerSingular + hs + `(?:helps|builds|develops|delivers|provides|serves|offers))\b`)

	reEmployerLeadDuration = regexp.MustCompile(`\bfor` + hs + durationQual + employerYears + `,` + hs +
		`(?:we(?:['’]ve|` + hs + `(?:have|had))|` + employerSingular + hs + `(?:has|had))` + hs +
		`(?:been|` + employerActivity + `)\b`)

	// reEmployerCompanyLead matches an explicit employer attribution immediately
	// before "(a|an|the) ... company with/of/having N years", such as a copula
	// ("X is a B2B SaaS company with 15 years"), "as a ... company", or an appositive
	// delimiter ("Acme, a B2B SaaS company with 15 years").
	reEmployerCompanyLead = regexp.MustCompile(`(?:(?:\b(?:is|are|was|were|be|been|being|remains?|became|becomes|as)|['’](?:s|re))` + hs + `|(?:,|—|–|\()[ \t]*|` + hs + `-` + hs + `)$`)

	// reSubjectPreposition rejects a singular employer noun that is the object of a
	// preposition modifying a candidate subject ("the ideal candidate for our team has 5+ years").
	reSubjectPreposition = regexp.MustCompile(`\b(?:for|on|in|at|of|to|with|from|into|join(?:s|ed|ing)?|leading|representing|supporting|within)` + hs + `$`)

	reCandidateClause = regexp.MustCompile(`\b(?:who|whom|whose|someone|somebody|candidate|applicant)\b`)

	// A later clause can describe the opening independently of the employer's age.
	// Keep coordinated verbs such as "building and looking" in the same clause.
	reLeadClauseEnd = regexp.MustCompile(`[\n.!?;:,]|\b(?:but|and|while)` + hs + `(?:we|you|this|the|our|a|an)\b`)

	// reNonEmployerDuration rejects a "been ..." or role-scoped clause that states a
	// hiring search, instruction, or requirement rather than operating history.
	reNonEmployerDuration = regexp.MustCompile(`\b(?:looking|searching|seeking|asking|asked|requesting|requested|requiring|required|hoping|waiting|aiming|targeting|budgeting|instructed|instructing|instructions?|role|position|vacancy|opening)\b`)

	// reExperienceTail rejects a "for <N years>" duration when followed by "of ... experience",
	// which states required experience ("designed this role for 5+ years of experience"),
	// not how long the employer has operated.
	reExperienceTail = regexp.MustCompile(`^(?:` + hs + `of(?:` + hs + `[a-z0-9+/.-]+){0,3})?` + hs + `experience\b`)

	// reCandidateObject rejects an introductory "With N years of experience, we <verb> ..."
	// when the verb addresses the candidate or introduces instructions/perks rather than
	// the company's product or customers.
	reCandidateObject = regexp.MustCompile(`^` + hs + `(?:[a-z-]+` + hs + `){0,5}?(?:you|your|candidates?|applicants?|instructions?|onboarding|mentorship|relocation|equity|benefits|salary|salaries|compensation|bonus|pay|wages?|perks?|roles?|jobs?|positions?)\b`)
	// A relative clause or prepositional phrase can name the product's users
	// without making them the direct object of the employer's verb.
	reProductContext = regexp.MustCompile(`\b(?:software|tools?|products?|platforms?|services?|apps?|systems?|solutions?)` + hs + `(?:that|which|where|for|to|with|by|about)\b`)
)

// experienceText returns the description lowercased as plain text with preferred
// sections and optional clauses blanked. MaskPreferred runs first while HTML headings
// remain intact; HTML is then rendered to plain text so inline tags like <strong>
// cannot split employer-age phrases while block elements preserve line boundaries.
func experienceText(description string) string {
	s := reqextract.MaskPreferred(description)
	if reHTMLTag.MatchString(s) {
		s = htmltext.ToTextFull(joinSourceLines(s))
	} else if strings.ContainsRune(s, '&') {
		s = htmltext.ToTextFull(s)
	}
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return maskOptionalClauses(strings.ToLower(s))
}

// maskEmployerAge blanks year figures attributed to the employer while preserving
// candidate requirements and punctuation boundaries.
func maskEmployerAge(s string) string {
	s = maskMatches(s, reEmployerCompany, func(start, _ int) bool {
		return employerCompanyPhrase(s, start)
	})
	s = maskMatches(s, reEmployerPossession, func(start, _ int) bool {
		return !reSubjectPreposition.MatchString(s[:start])
	})
	s = maskMatches(s, reEmployerDuration, func(start, end int) bool {
		if reSubjectPreposition.MatchString(s[:start]) {
			return false
		}
		if reNonEmployerDuration.MatchString(s[start:end]) || reCandidateClause.MatchString(s[start:end]) {
			return false
		}
		return !reExperienceTail.MatchString(s[end:])
	})
	s = maskMatches(s, reEmployerIntro, func(start, end int) bool {
		object := reCandidateObject.FindString(s[end:])
		return atClauseStart(s, start) && (object == "" || reProductContext.MatchString(object))
	})
	s = maskMatches(s, reEmployerLeadDuration, func(start, end int) bool {
		if !atClauseStart(s, start) {
			return false
		}
		tail := s[end:]
		if boundary := reLeadClauseEnd.FindStringIndex(tail); boundary != nil {
			tail = tail[:boundary[0]]
		}
		return !reNonEmployerDuration.MatchString(tail)
	})
	return s
}

func maskMatches(s string, re *regexp.Regexp, shouldMask func(start, end int) bool) string {
	locs := re.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	changed := false
	for _, loc := range locs {
		if shouldMask != nil && !shouldMask(loc[0], loc[1]) {
			continue
		}
		if !changed {
			b.Grow(len(s))
			changed = true
		}
		b.WriteString(s[last:loc[0]])
		b.WriteString(reqextract.BlankWords(s[loc[0]:loc[1]]))
		last = loc[1]
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// Look back through at most four modifiers. The first article found can be
// part of a modifier ("Series A"), so only stop at an attributed article.
func employerCompanyPhrase(s string, companyStart int) bool {
	pos := companyStart
	for mods := 0; mods <= 4; mods++ {
		wsEnd := pos
		for pos > 0 && (s[pos-1] == ' ' || s[pos-1] == '\t') {
			pos--
		}
		if pos == wsEnd || pos == 0 {
			return false
		}
		tokEnd := pos
		for pos > 0 && isCompanyWordChar(s[pos-1]) {
			pos--
		}
		tok := s[pos:tokEnd]
		if tok == "a" || tok == "an" || tok == "the" {
			if pos > 0 {
				r, _ := utf8.DecodeLastRuneInString(s[:pos])
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '’' {
					return false
				}
			}
			prefix := s[:pos]
			if atClauseStart(s, pos) || reEmployerCompanyLead.MatchString(prefix) {
				return true
			}
			// "Join a company" introduces the employer, unlike "you will join a company".
			lead := strings.TrimRight(prefix, " \t")
			if tok != "the" && strings.HasSuffix(lead, "join") && atClauseStart(s, len(lead)-len("join")) {
				return true
			}
			if reSubjectPreposition.MatchString(prefix) {
				return false
			}
		}
		if mods == 4 || !isCompanyModifierToken(tok) {
			return false
		}
	}
	return false
}

func isCompanyWordChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == ',' || c == '_' || c == '\''
}

func isCompanyModifierToken(tok string) bool {
	tok = strings.TrimSuffix(tok, ",")
	if len(tok) == 0 || tok[0] < 'a' || tok[0] > 'z' {
		return false
	}
	switch tok {
	case "for", "on", "in", "at", "of", "to", "with", "from", "into", "within":
		return false
	}
	for i := 1; i < len(tok); i++ {
		c := tok[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// atClauseStart reports whether offset pos in s begins a sentence, line, or
// punctuation-delimited clause (ignoring horizontal spaces and a line-leading bullet).
func atClauseStart(s string, pos int) bool {
	i := pos
	for i > 0 && (s[i-1] == ' ' || s[i-1] == '\t') {
		i--
	}
	if i == 0 {
		return true
	}
	switch s[i-1] {
	case '\n', '.', '!', '?', ';', ':':
		return true
	case '-', '*':
		j := i - 1
		for j > 0 && (s[j-1] == ' ' || s[j-1] == '\t') {
			j--
		}
		return j == 0 || s[j-1] == '\n'
	}
	return false
}

// reRangeYears captures the low end of an "N-M years" range; rePlainYears captures
// "N years" / "N+ years" / "N yrs". Both require the number to sit next to a
// year word, so unrelated digits are ignored.
var (
	reRangeYears = regexp.MustCompile(`\b(\d{1,2})\s*(?:-|–|to)\s*\d{1,2}\s*(?:years?|yrs?)`)
	rePlainYears = regexp.MustCompile(`\b(\d{1,2})\s*\+?\s*(?:years?|yrs?)`)
)

// reNoExperience matches an explicit statement that the ROLE needs no prior
// experience. The requirement word must follow the noun with at most a copula
// between, because the same words scoped to an object say the opposite thing about
// the job: "no prior experience WITH Kubernetes is required" makes the tool
// optional while the role may still want a decade.
var reNoExperience = regexp.MustCompile(`\bno\s+(?:prior\s+|previous\s+)?experience\s+(?:is\s+)?(?:required|necessary|needed)\b`)

// reScopedToObject rejects a match whose object TRAILS the requirement word
// instead of leading it — "no prior experience is required WITH our CRM" scopes
// the statement exactly as "…with our CRM is required" does, and guarding only one
// word order let the other through. Go's regexp is RE2 and has no lookahead, so
// the tail is tested separately rather than folded into the pattern above.
//
// A trailing "for" is deliberately absent: "no experience necessary FOR this
// position" is the ordinary entry-level phrasing, where the object is the role
// itself rather than a tool.
var reScopedToObject = regexp.MustCompile(`^\s*(?:with|in|using)\b`)

// statesNoExperience reports whether the description carries an unscoped
// no-experience statement. A description may carry both — a scoped mention and a
// plain one — so every match is examined and one clean statement is enough.
func statesNoExperience(s string) bool {
	for _, loc := range reNoExperience.FindAllStringIndex(s, -1) {
		if !reScopedToObject.MatchString(s[loc[1]:]) {
			return true
		}
	}
	return false
}

// ExperienceYearsMin extracts the minimum required years of experience from the
// description, or nil when none is stated. It takes the smallest year figure
// mentioned next to a year word (the conservative floor) and ignores age phrases
// and out-of-range numbers. An explicit "no prior experience required" resolves
// to 0 — the entry-level population states its requirement in prose rather than
// as a figure, and reading digits alone left it indistinguishable from silence.
func ExperienceYearsMin(description string) *int {
	s := ageNoise.ReplaceAllString(experienceText(description), " ")
	best := -1
	// Zero is the smallest value the walk below can reach, so seeding it also settles
	// precedence: an explicit statement outranks any figure mentioned elsewhere, which
	// is the conservative floor already in force between competing figures.
	if statesNoExperience(s) {
		best = 0
	}
	s = maskEmployerAge(s)
	consider := func(re *regexp.Regexp) {
		for _, m := range re.FindAllStringSubmatch(s, -1) {
			n, err := strconv.Atoi(m[1])
			if err != nil || n < 0 || n > experienceCap {
				continue
			}
			if best == -1 || n < best {
				best = n
			}
		}
	}
	consider(reRangeYears)
	consider(rePlainYears)
	if best == -1 {
		return nil
	}
	return &best
}

// englishRank orders the vocabulary lowest→highest so the minimum named level is
// returned — the conservative floor, matching "minimum English level required".
var englishRank = map[string]int{"a1": 1, "a2": 2, "b1": 3, "b2": 4, "c1": 5, "c2": 6, "native": 7}

// englishWindow is the byte gap allowed between an English keyword and a level word
// for the two to count as one signal. Sized for Russian (2 bytes/rune), so ~15 runes.
const englishWindow = 30

// truncateRunes clamps s to at most max runes, rune-boundary safe. Local rather than
// shared: this package stays free of any dependency beyond its own dict-only matching.
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// near reports whether any match of phrase in s lies within englishWindow bytes of one
// of kws (English keyword match spans, precomputed once by the caller) without a
// sentence boundary between them.
func near(s string, kws [][]int, phrase *regexp.Regexp) bool {
	for _, p := range phrase.FindAllStringIndex(s, -1) {
		if spanNear(s, kws, p[0], p[1]) {
			return true
		}
	}
	return false
}
