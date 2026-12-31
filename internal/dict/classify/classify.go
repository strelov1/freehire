// Package classify derives a job's seniority and role category deterministically from its title. It is a curated dictionary, not a model: it resolves known English, Russian, German, Dutch, Danish, Spanish, Portuguese, French, Polish, Croatian and Serbian, Slovenian, Turkish, Vietnamese, Korean, Japanese and Chinese title terms and emits nothing for what it cannot resolve. Canonical values come from the vocabularies the enrichment contract defines (vocab.SeniorityValues / vocab.CategoryValues), so the parser, the enrichment payload and the search facet share one set of values.
package classify

import (
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/strelov1/freehire/internal/dict/wordmatch"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// Classification is the seniority and role category parsed from a job title.
// Each field is "" when the title states nothing the dictionary resolves.
type Classification struct {
	Seniority string // "" or one of vocab.SeniorityValues
	Category  string // "" or one of vocab.CategoryValues
}

// Parse resolves a job title to its seniority and category. It never guesses;
// an unresolved field is "".
func Parse(title string) Classification {
	lower := strings.ToLower(title)
	return Classification{
		// The grade is read with the grade-blind role names cut out, so a grade word owned by a role name ("Member of Technical Staff") is not mistaken for the grade. The category uses its own alias masks.
		Seniority: matchSeniority(lower),
		Category:  matchCategory(lower),
	}
}

// foldCategoryText is the title as the category tables read it: a tab or a no-break space read as a plain space (a multi-word alias, a veto as much as a craft, must match across it), the Brazilian-Portuguese gender parentheticals folded ("Operador(a) de Caixa" must not be recognised as non-technical yet filed nowhere, as IsNonTech folds them), the French "chef de ..."/"CFO" folded, and runs of spaces collapsed. A newline is kept: Categories reads each line on its own. Parse and Categories read the same text.
func foldCategoryText(lower string) string {
	return collapseCategorySpaces(unchefFrench(ptGenderSuffix.Replace(plainSpaces(lower))))
}

// plainSpaces turns every horizontal space that is not a plain one (a tab, a no-break space) into a plain space.
func plainSpaces(text string) string {
	if !strings.ContainsFunc(text, otherSpace) {
		return text
	}
	return strings.Map(func(r rune) rune {
		if otherSpace(r) {
			return ' '
		}
		return r
	}, text)
}

// otherSpace reports a tab or a horizontal space outside ASCII (no-break, em, ideographic).
func otherSpace(r rune) bool { return r == '\t' || (r > unicode.MaxASCII && unicode.Is(unicode.Zs, r)) }

// matchCategory resolves the role category of an already-lowercased title: the ordered table walk plus one translation, categoryNone (the sentinel a blind alias carries) is served as "".
func matchCategory(lower string) string {
	lower = foldCategoryText(lower)
	c := matchOrdered(mainCategoryView(lower), categoryTable)
	if c == "" {
		c = matchLanguageCategory(lower)
	}
	if c == "" {
		c = matchVietnameseCategory(lower)
	}
	if c == "" {
		c = matchFinanceTail(lower)
	}
	if c == categoryNone {
		return ""
	}
	return c
}

// matchLanguageCategory is the per-language fallback for a folded title the main table left empty: the German (german.go), Dutch and Danish heads, then Spanish, Portuguese (unless the Spanish table vetoed the title), French, Polish, Croatian/Serbian (bcs.go) and Turkish (turkish.go), in that order. Vietnamese (vietnamese.go) is not part of it: Parse and Categories read it differently. Parse and Categories share this chain so they cannot drift.
func matchLanguageCategory(lower string) string {
	if c := matchHeads(lower, germanCategoryTable); c != "" {
		return c
	}
	if c := matchHeads(lower, dutchCategoryTable); c != "" {
		return c
	}
	if c := matchHeads(lower, danishCategoryTable); c != "" {
		return c
	}
	c := matchSpanishCategory(lower)
	if c == "" {
		c = matchPortugueseCategory(lower)
	}
	if c == "" {
		c = matchFrenchCategory(lower)
	}
	if c == "" {
		c = matchPolishCategory(lower)
	}
	if c == "" {
		c = matchBCSCategory(lower)
	}
	if c == "" {
		c = matchTurkishCategory(lower)
	}
	return auditInField(c, lower)
}

// backEndShiftPatterns are the "back end" that names a SHIFT, not server-side software: a plant or hospital on a compressed week splits it into a front end and a back end, and titles carry the half beside the day or night ("Registered Nurse - Back End Days", "Machine Operator - Back End Relief").
//
// The shift is cut before the category match so the rest of the title decides, unlike a categoryNone pin, which stops the walk. Each span is matched whole on word boundaries, so "Backend Developer - Night Shift" keeps its reading.
var backEndShiftPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bback[\s-]?end[\s,()-]*(?:days?|nights?|shift|relief)\b`),
	regexp.MustCompile(`\b(?:days?|nights?|cww)[\s,()-]*back[\s-]?end\b`),
}

// cutBackEndShifts replaces every backEndShiftPatterns span with a space, keeping the surrounding word boundaries. Parse and Categories both apply it.
func cutBackEndShifts(lower string) string {
	for _, shift := range backEndShiftPatterns {
		lower = shift.ReplaceAllString(lower, " ")
	}
	return lower
}

// matchSeniority resolves the grade of an already-lowercased title after cutting every gradeBlindPhrases occurrence, replaced by a space so word boundaries survive ("senior member of technical staff" still offers "senior"). Plain substring replacement suffices: every phrase is multi-word. The early-careers desks (earlyCareersDeskPatterns) are cut the same way, by shape.
func matchSeniority(lower string) string {
	for _, phrase := range gradeBlindPhrases {
		lower = strings.ReplaceAll(lower, phrase, " ")
	}
	for _, desk := range earlyCareersDeskPatterns {
		lower = desk.ReplaceAllString(lower, " $1 ")
	}
	if ssrRendering.MatchString(lower) && (!openingSSR.MatchString(lower) || ssrTechniques.MatchString(lower)) {
		lower = ssrWord.ReplaceAllString(lower, " ")
	}
	lower = semiSenior.ReplaceAllString(lower, "ssr")
	executive := mentionsExecutive(lower)
	if executive {
		lower = foldExecutive(lower)
	}
	grade := matchOrdered(lower, seniorityTable)
	// A junior or an intern beside "director" is the grade of the job: "Junior Account Director", "Trainee Director".
	if grade == "director" {
		if entry := entryDirector(lower); entry != "" {
			return entry
		}
	}
	if grade != "" && (grade == "c_level" || !slices.Contains(executiveGrades, grade)) {
		return grade
	}
	// The other tables still read below a VP, a director or a head: a CV that lists a "Director of Operations" can say "Directeur général" on its next line.
	if local := matchLanguageSeniority(lower); grade == "" || local == "c_level" {
		grade = local
	}
	if grade == "" && executive && directorWord.MatchString(lower) {
		return "director"
	}
	return grade
}

// entryDirector is the junior or intern grade of a text whose every "director" line carries one, or "". Parse also reads a whole CV, where the internship on one line and the directorship on another are two jobs.
func entryDirector(lower string) string {
	var lines []string
	for line := range strings.SplitSeq(lower, "\n") {
		if matchOrdered(line, seniorityTable) != "director" {
			continue
		}
		if matchOrdered(line, entrySeniorityTable()) == "" {
			return ""
		}
		lines = append(lines, line)
	}
	// Read together, so the table's precedence decides between the lines and not their order.
	return matchOrdered(strings.Join(lines, "\n"), entrySeniorityTable())
}

// entrySeniorityTable is the junior and intern rows of seniorityTable.
var entrySeniorityTable = sync.OnceValue(func() []aliasEntry {
	return slices.DeleteFunc(slices.Clone(seniorityTable), func(e aliasEntry) bool {
		return e.canonical != "junior" && e.canonical != "intern"
	})
})

// matchLanguageSeniority reads the grade words the main table does not carry: the Japanese, Chinese and Korean ones, then the Indian rungs and entry-hire words (india.go), then German, Dutch, Danish, Spanish, Portuguese, French, Polish, Croatian/Serbian, Turkish and Vietnamese, in that order.
func matchLanguageSeniority(lower string) string {
	if s := matchOrdered(lower, japaneseSeniorityTable); s != "" {
		return s
	}
	if s := matchOrdered(lower, chineseSeniorityTable); s != "" {
		return s
	}
	if s := matchKoreanSeniority(lower); s != "" {
		return s
	}
	if s := matchOrdered(lower, indianSeniorityTable); s != "" {
		return s
	}
	if s := matchHeads(foldGermanSeniority(lower), germanSeniorityTable); s != "" {
		return s
	}
	if s := matchHeads(foldDutchSeniority(lower), dutchSeniorityTable); s != "" {
		return s
	}
	if s := matchHeads(lower, danishSeniorityTable); s != "" {
		return s
	}
	if s := matchOrdered(foldSpanishSeniority(lower), spanishSeniorityTable); s != "" {
		return s
	}
	if s := matchPortugueseSeniority(lower); s != "" {
		return s
	}
	if s := matchFrenchSeniority(lower); s != "" {
		return s
	}
	if s := matchPolishSeniority(lower); s != "" {
		return s
	}
	if s := matchBCSSeniority(lower); s != "" {
		return s
	}
	if s := matchTurkishSeniority(lower); s != "" {
		return s
	}
	return matchVietnameseSeniority(lower)
}

// semiSenior is Latin America's spelled-out middle grade — "Semi Senior",
// "Semi-Senior", "Semisenior", "Semi Sr" — which contains "senior" and would otherwise
// read as it. matchSeniority folds it to "ssr", the abbreviation the same postings use.
var semiSenior = regexp.MustCompile(`\bsemi[\s-]?(?:senior|sr)\b`)

// ssrRendering is a frontend title whose "SSR" is server-side rendering, not the grade:
// "Frontend Engineer (SSR, Next.js)". Such a title's bare "ssr" (ssrWord) is cut first. A
// framework name alone does not qualify: "Desarrollador React Ssr" is a LatAm grade.
var (
	ssrRendering = regexp.MustCompile(`\b(?:next\.?js|nuxt|ssg|csr|server[\s-]side|rendering)\b`)
	ssrWord      = regexp.MustCompile(`\bssr\b`)
	// openingSSR is a title that opens with the grade ("Ssr Fullstack Developer (Node.js +
	// Next.js)"). An opening SSR beside another rendering technique ("SSR / SSG Developer")
	// is still the technique: ssrTechniques.
	openingSSR    = regexp.MustCompile(`^[^\p{L}\p{N}]*ssr\b`)
	ssrTechniques = regexp.MustCompile(`\b(?:ssg|csr|isr|server[\s-]side|rendering)\b`)
)

// Categories resolves every category the text mentions (each alias that occurs as a whole word), distinct and in precedence order. Unlike Parse, which keeps the single strongest, it surfaces the full set a résumé spans (a backend engineer who also does ML). Empty when nothing resolves.
//
// A blind alias contributes nothing: categoryNone is not a category.
//
// The product-leadership tail is read under a stricter rule: one of its aliases counts only where it runs into no claimed span, overlapping it or meeting it across a space. Its prefixed forms name the craft right after them ("Head of Product Design" is design, "Head of Product Engineering" nothing), and that craft lies beside the prefix, not around it; a role set apart still counts ("Head of Product / Backend Engineer").
//
// The text is folded and, on every line the main table resolves nothing for, read through the per-language chain and the finance tail exactly as Parse reads a title, so the category Parse gives a title is among the ones Categories returns. Both steps run per line: the folds look at the whole string they get (the French "CFO" rewrite fires on any French maintenance word), and the language folds join whitespace, which would let an alias span a line break of a résumé.
func Categories(text string) []string {
	lines := strings.Split(strings.ToLower(text), "\n")
	for i, line := range lines {
		lines[i] = foldCategoryText(line)
	}
	lower := strings.Join(lines, "\n")
	view := mainCategoryView(lower)
	var r spanReader
	r.read(view, primaryCategoryTable, within)
	r.read(view, productLeadershipTable, runsInto(view))
	out := slices.DeleteFunc(r.out, func(c string) bool { return c == categoryNone })
	for _, line := range lines {
		if matchOrdered(mainCategoryView(line), categoryTable) != "" {
			continue
		}
		c := matchLanguageCategory(line)
		if c == "" && matchVietnameseCategory(line) == "" {
			c = matchFinanceTail(line)
		}
		if c != "" && c != categoryNone && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return appendVietnameseCategories(out, lower)
}

// mainCategoryView is the folded text as the main category table reads it.
func mainCategoryView(folded string) string {
	return koreanCategoryNoise.Replace(cutBackEndShifts(folded))
}

var repeatedCategorySpaces = regexp.MustCompile(` {2,}`)

func collapseCategorySpaces(text string) string {
	if strings.Contains(text, "  ") {
		return repeatedCategorySpaces.ReplaceAllString(text, " ")
	}
	return text
}

// matchAllOrdered returns the distinct canonical values of every alias, in priority order, that occurs as a whole word in title. Aliases sharing a canonical ("backend"/"back-end") are deduplicated, first seen wins.
//
// An occurrence wholly inside the span an EARLIER alias already matched does not count: the table's precedence applied per occurrence. "Front End Cashier" was read by the retail alias declared above the frontend one, and "Information Security Officer" must not pick up the guard category of the "security officer" it contains. A shorter alias that also occurs OUTSIDE every claimed span still counts: "Security Officer, Information Security" names both.
func matchAllOrdered(title string, tables ...[]aliasEntry) []string {
	var r spanReader
	for _, table := range tables {
		r.read(title, table, within)
	}
	return r.out
}

// spanReader is matchAllOrdered's state across tables: the distinct canonicals found, in
// order, and every span an alias has claimed so far.
type spanReader struct {
	out     []string
	claimed [][2]int
}

// read counts each alias of table that occurs in title unless hidden says a claimed span
// hides that occurrence. Every occurrence claims its span, counted or not.
func (r *spanReader) read(title string, table []aliasEntry, hidden func(span [2]int, claimed [][2]int) bool) {
	for _, e := range table {
		hit := false
		for _, span := range occurrences(title, e.alias) {
			if !hidden(span, r.claimed) {
				hit = true
			}
			r.claimed = append(r.claimed, span)
		}
		if hit && !slices.Contains(r.out, e.canonical) {
			r.out = append(r.out, e.canonical)
		}
	}
}

// occurrences returns the [start,end) spans of every whole-word occurrence of term in s.
func occurrences(s, term string) [][2]int {
	var out [][2]int
	for from := 0; from < len(s); {
		i := strings.Index(s[from:], term)
		if i < 0 {
			break
		}
		start := from + i
		end := start + len(term)
		if titleBoundary(s, start, end) {
			out = append(out, [2]int{start, end})
		}
		from = start + 1
	}
	return out
}

// within reports whether span lies wholly inside one of the claimed spans.
func within(span [2]int, claimed [][2]int) bool {
	for _, c := range claimed {
		if c[0] <= span[0] && span[1] <= c[1] {
			return true
		}
	}
	return false
}

// runsInto reports, for a span of text, whether it overlaps a claimed span or meets one
// across a single space (the category folds turn every horizontal space into one plain
// space).
func runsInto(text string) func(span [2]int, claimed [][2]int) bool {
	return func(span [2]int, claimed [][2]int) bool {
		next := -1
		if span[1] < len(text) && text[span[1]] == ' ' {
			next = span[1] + 1
		}
		for _, c := range claimed {
			if (span[0] < c[1] && c[0] < span[1]) || c[0] == next {
				return true
			}
		}
		return false
	}
}

// CategoryAliases maps each category canonical to the title aliases that resolve to it (the inverse of the alias table); SeniorityAliases does the same for grades. Exposed so the web role picker can search roles by shorthand ("sre"/"sysadmin"/"sr").
//
// The vocabulary is multilingual (Hungarian, German, Spanish, Portuguese, French, Russian, Polish, Czech, Slovak, Slovenian, Croatian, Serbian, Ukrainian, Bulgarian), so a caller matching these terms against anything but a title should say so: a URL slug is ASCII and needs them transliterated first (see internal/ingest/sources' Profession prefilter).
//
// The blind aliases are omitted: their sentinel is not a category and would show up as a pickable value in the generated web contracts.
func CategoryAliases() map[string][]string {
	out := invertAliases(slices.Concat(categoryTable, financeTailTable))
	delete(out, categoryNone)
	return out
}

func SeniorityAliases() map[string][]string { return invertAliases(seniorityTable) }

func invertAliases(table []aliasEntry) map[string][]string {
	out := make(map[string][]string, len(table))
	for _, e := range table {
		out[e.canonical] = append(out[e.canonical], e.alias)
	}
	return out
}

// matchOrdered returns the canonical value of the first alias (in priority order)
// that occurs as a whole word in title, or "" if none match. Ordering encodes
// precedence: the most specific / highest-rank alias is checked first, so a title
// carrying several grade words ("Lead Senior") resolves the stronger one.
func matchOrdered(title string, table []aliasEntry) string {
	for _, e := range table {
		if wordmatch.Contains(title, e.alias, titleBoundary) {
			return e.canonical
		}
	}
	return ""
}
