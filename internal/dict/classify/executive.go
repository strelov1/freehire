package classify

import (
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// This file prepares a lowercased title for the executive rows of seniorityTable: the C-suite, VP, director and head. Their words often name somebody else ("Executive Assistant to the CEO"), something else ("Head Start Teacher", "CTO Advisory", "Technicien CFO") or a manager's job ("Directeur de magasin"), and an office has more spellings than a table can list ("Chief Risk & Compliance Officer").
//
// What is cut takes only its own grade along: the "Senior Executive Assistant to the CEO" stays senior.

// executiveStems open every word this file reads. One title in twelve has any of them, and the rest skip its patterns.
var executiveStems = []string{
	"head", "chief", "direct", "diret", "direkt", "dyrekt", "president", "président", "vp", "v.p", "v. p",
	"ceo", "cfo", "coo", "cio", "cto", "ciso", "chro", "cpo", "директор", "руководител",
}

// mentionsExecutive reports whether a lowercased title may state an executive grade.
func mentionsExecutive(lower string) bool {
	return slices.ContainsFunc(executiveStems, func(stem string) bool { return strings.Contains(lower, stem) })
}

// foldExecutive writes every spelling of an executive grade the way seniorityTable lists it and cuts the words that state none. A whole CV comes here too, so each line stands on its own: "Reporting to the CEO" must not hide the titles below it.
func foldExecutive(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if mentionsExecutive(line) {
			lines[i] = foldExecutiveLine(line)
		}
	}
	return strings.Join(lines, "\n")
}

func foldExecutiveLine(lower string) string {
	lower = viceSpelling.ReplaceAllString(lower, "vp")
	lower = directorGender.ReplaceAllString(lower, "director")
	for _, blind := range executiveBlind {
		lower = blind.ReplaceAllString(lower, " ")
	}
	if !productChief.MatchString(lower) {
		lower = strings.ReplaceAll(lower, "cpo", " ")
	}
	lower = foldFrenchCFO(lower)
	lower = russianTeamLead.Replace(lower)
	// The office is the one the last "chief" opens: "Chief Engineer reporting to the Chief Financial Officer" keeps its first.
	lower = chiefOfficer.ReplaceAllStringFunc(lower, func(m string) string {
		return m[:strings.LastIndex(m, "chief")] + "chief executive"
	})
	lower = chiefOfStaffToo.ReplaceAllString(lower, "$1 / $2")
	lower = standaloneHead.ReplaceAllString(lower, "head of$1")
	lower = headOfFunction.ReplaceAllString(lower, "${2}head of ${1}${3}")
	return cutServed(lower)
}

// cSuite are the abbreviations of the C-suite in seniorityTable.
const cSuite = `(?:ceo|cfo|coo|cio|cto|ciso|chro|cpo)`

var cSuiteWord = regexp.MustCompile(`\b` + cSuite + `\b`)

// viceSpelling is every way a vice president is written out.
var viceSpelling = regexp.MustCompile(`\bvice[\s-]+pr[eé]sident(?:e|s)?\b|\bv\.\s?p\b\.?`)

// directorGender is the Spanish "Director/a", "Director-a", "Director/as", "Director(a)": the feminine would part it from the word that makes it the board ("Director/a General").
var directorGender = regexp.MustCompile(`\bdirector(?:[/-]as?\b|\(a\))`)

// executiveBlind are the phrases whose executive word states no executive grade.
var executiveBlind = []*regexp.Regexp{
	// An AVP leads a desk at a bank or an account at a services firm, a rung below the vice president.
	regexp.MustCompile(`\b(?:assistant|associate|asst|assoc)\.?\s+vp\b`),
	// A craft, a licensed trade or a statutory office.
	regexp.MustCompile(`\b(?:company|corporate) secretary\b|\bart[\s-]director\b|\bdirect(?:eur|rice) artistique\b|\bdirector of photography\b|\bfuneral director\b|(?:^|[^\p{L}])арт[\s-]?директор\p{L}*`),
	// Whoever runs one shop, one restaurant or one building site, which other languages call its director: the Store Manager's job, and a manager states no grade.
	regexp.MustCompile(`\bstore director\b|\bdirektor\S*\s+(?:/\s*direktorica\s+)?(?:poslovnic|poslovalnic|prodavaonic|prodavnic)\p{L}*`),
	regexp.MustCompile(`\bdirect(?:eur|rice)\S*\s+(?:/\s*directrice\s+)?(?:adjoint\S*\s+)?d[eu]\s+(?:magasin|supermarch|restaurant|restauration)\p{L}*`),
	regexp.MustCompile(`\bdirector\S*\s+de\s+(?:tienda|restaurante|sucursal)\b|\bdiret?c?tor\S*\s+(?:adjunt\S*\s+)?(?:de\s+)?obras?\b`),
	regexp.MustCompile(`директор\p{L}*\s+(?:магазин|салон|ресторан|кафе|офиса продаж|м\.?\s?косметик)\p{L}*`),
	// The Russian "руководитель" of a project is its manager, of a choir or a hobby group its teacher.
	regexp.MustCompile(`(?:музыкальн|классн)\p{L}*\s+руководител\p{L}*|руководител\p{L}*\s+(?:проект(?:а|ов|у|ом|ами|ы)?(?:$|[^\p{L}])|(?:кружк|клубн|студи|физическ|полет)\p{L}*)|руководител\p{L}*\s+(?:\p{L}+\s+)?коллектив\p{L}*`),
	// Not a person: the anatomy and three places.
	regexp.MustCompile(`\bhead\s*(?:,|&|/|-|and)\s*neck\b|\b(?:hilton|indian|diamond) head\b`),
	// The senior hand of a trade, with its unit in front ("Regional Head Chef"), and the head office.
	regexp.MustCompile(`\bhead\s+(?:(?:it|sales|finance)\s+)?(?:chef|coach|nurse|office|technician|assistant|clerk)\b`),
	// The field CTO is a vendor's senior pre-sales engineer.
	regexp.MustCompile(`\bfield ` + cSuite + `\b`),
	// The desk that works for the office, or the advice sold to it.
	regexp.MustCompile(`\b` + cSuite + `(?:['’]?s)?[\s-]+(?:advisory|agents?|access|agenda|area|audit|consult\p{L}*|department|domain|ebene|function|group|insights|level|office|org|organi[sz]ation|practice|program|programme|services|solutions|staff|suite|support|task\s?force|team|track|unit)\b|\bbereichs? ` + cSuite + `\b`),
	// The department named after its chief: "Chief Data Office - Associate", "Chief Investment Office (CIO)".
	regexp.MustCompile(`\bchief (?:[\p{L}&]+ ){1,3}office\b(?:\s*\(` + cSuite + `\))?`),
	// A French school's guidance centre.
	regexp.MustCompile(`\bpsychologue\b.*\bcio\b`),
	// A ship's or an army's rank.
	regexp.MustCompile(`\bchief (?:petty |warrant )?officer\b`),
}

// chiefOfficer is an office of the C-suite spelled out: "Chief Financial Officer", "Chief Diversity, Equity & Inclusion Officer", "Chief Audit Executive".
var chiefOfficer = regexp.MustCompile(`\bchief(?:\s+|-)(?:[\p{L}&][\p{L}&.,'’/]*(?:\s+|-)){1,6}?(?:officers?|executive)\b`)

// productChief is "CPO" as a title of its own ("CPO", "Co-Founder / CPO (remote)", "Co-Founder & CPO"). Beside other words it is certified pre-owned cars, co-packaged optics or a prosthetist's licence.
var productChief = regexp.MustCompile(`^cpo\s*/|(?:^|/\s*|\bfounding\s+|\bfounder\s*(?:[&,–—-]|and\b)\s*)cpo\s*(?:$|[(|,–—-]|(?:&|and)\s+co-?\s?founder\b)`)

// standaloneHead is a head whose unit stands apart: "Practice Head", "Head - Payroll", "Head, Supply Chain", "Sales Head (B2B)". Before another word it is the senior hand of a trade ("Head Chef", "Head Coach", "Head Nurse").
var standaloneHead = regexp.MustCompile(`\bhead(\s*(?:$|[,:|(–—]|-\s)|\s+-)`)

// headOfFunction is the Indian head whose function follows without "of" ("Head HR", "Practice Head Data & Analytics"): the function or the unit gives it away.
var headOfFunction = regexp.MustCompile(`\bhead (hr|human resources|business development|operations|sales|marketing|finance|taxation|engineering|it|supply chain|product management|project management|project development|strategy|digital|procurement|compliance|risk|legal|customer experience)\b|\b((?:department|division|section|practice|branch|unit|group|region|regional|area|cluster|zone|zonal|country|site|plant) )head(\s)`)

// russianTeamLead renames the lead of a group or a team, whose Russian title opens with the word for the head of everything larger.
var russianTeamLead = strings.NewReplacer("руководитель группы", "тимлид", "руководитель команды", "тимлид")

// executiveGrades are the four executive levels, the grades cutServed hides.
var executiveGrades = []string{"c_level", "vp", "director", "head"}

// IsExecutive reports whether a grade is one of the four executive levels.
func IsExecutive(grade string) bool { return slices.Contains(executiveGrades, grade) }

// aide is a job that serves an executive, who is named after it.
var aide = regexp.MustCompile(strings.Join([]string{
	// "Assistant to the CEO", "Personal Assistant". The "Assistant Director" is a rank: servedUpToSeparator.
	`\bassistants?\s*(?:$|[,|(–—:]|-\s|(?:to|for|of|supporting)\b)`,
	`\b(?:executive|personal|administrative|management|private) assistants?\b`,
	`\b[pe]\.?a\.? to\b|\bdriver (?:to|for)\b|\breport(?:s|ed|ing)?(?: direct(?:ly)?)? (?:in)?to\b|\bworking (?:for|with|alongside) the\b|\bbras droit\b|\bauprès d`,
	// The assistant and the secretary of the other languages.
	`(?:^|[^\p{L}])(?:secret[aá]r(?:y|ies|i[oa])|secr[ée]taire|sekret\p{L}*|assistent(?:in|e)?|assistenz|assistante|asistente|ayudante|auxiliar|adjunt[oa](?:/a)? (?:al?|del?|d[oa])|adjoint\S* (?:au|à|du|de)|asistan\p{L}*|asystent\p{L}*|помощник\p{L}*|помічник\p{L}*|\p{L}*-?ассистент\p{L}*|асистент\p{L}*|секретар\p{L}*)(?:$|[^\p{L}])`,
	// A title that opens with the internship.
	`^[^\p{L}]*(?:interns?\b|internship|externship|praktik\p{L}*|werkstudent\p{L}*|working student|alternan\p{L}*|stage\s*[-–:]|stage (?:en|de)\b)`,
}, "|"))

// servedUpToSeparator is an executive named within one part of the title: the rank below ("Assistant Program Director") and the office somebody works in ("Office of the CEO"). A rank set apart is the job's own: "Assistant General Counsel - Vice President".
var servedUpToSeparator = regexp.MustCompile(`\b(?:assistant\s+|office of\s+)\p{L}(?:[^,|(–—/:;-]|\p{L}-\p{L})*`)

// servesChief is anyone else who works for the C-suite: "Chief of Staff, CTO", "Business Manager to the CEO". Only the C-suite is hidden after it: a chief of staff can be a vice president, and "Chief of Staff / COO" is two titles.
var servesChief = regexp.MustCompile(`\bchief[\s-]of[\s-]staff\b(?:\s*[^\s/].*)?|\bto (?:the |our )?(?:group |global )?(?:` + cSuite + `|chief executive|president|managing director|general director)\b.*`)

var chiefOfStaff = regexp.MustCompile(`\bchief[\s-]of[\s-]staff\b`)

// chiefOfStaffToo is a chief of staff who holds an office as well, "Chief of Staff & COO": written with the slash servesChief stops at.
var chiefOfStaffToo = regexp.MustCompile(`\b(chief[\s-]of[\s-]staff) (?:&|and|\|) ((?:` + cSuite + `|chief executive)\b)`)

// officeStaff are the ranks that work in an executive's office or sell to it: "Analyst, Group COO", "Consultant CFO Transformation". A title set apart before theirs is its own (ownTitle): "CTO / Principal Consultant".
var officeStaff = regexp.MustCompile(`\b(?:analyst|associate|specialist|consultant)\p{L}*`)

// ownTitle is a title up to where the next one starts. A slash parts two. An "&", an "and" or a "|" does only between the office and a principal or a lead: the "CFO & Treasury Senior Analyst" and the "COO | Analyst" are one job.
var ownTitle = regexp.MustCompile(`^(?:.* / |.*\b(?:` + cSuite + `|chief executive)\)? (?:&|and|\|) (?:principal|lead) $)`)

// executivesOwn is what belongs to an executive: "Director's Office", "CEO Assistant".
var executivesOwn = regexp.MustCompile(`\b(?:` + cSuite + `|chief executive|president|director|vp|head(?: of)?)(?:['’]s\b|\s+(?:executive |personal |office )*(?:assistants?|secretary|assisten\p{L}*|sekret\p{L}*)\b)`)

// cutServed cuts the grade of the executive somebody else works for, or a rung below.
func cutServed(lower string) string {
	lower = servesChief.ReplaceAllStringFunc(lower, func(m string) string {
		return cutGrades(chiefOfStaff.ReplaceAllString(m, " "), executiveGrades[:1])
	})
	if at := aide.FindStringIndex(lower); at != nil {
		lower = lower[:at[0]] + cutGrades(lower[at[0]:], executiveGrades)
	}
	lower = servedUpToSeparator.ReplaceAllStringFunc(lower, func(m string) string {
		if strings.HasPrefix(m, "assistant professor") {
			return m
		}
		return cutGrades(m, executiveGrades)
	})
	if at := officeStaff.FindStringIndex(lower); at != nil {
		own := len(ownTitle.FindString(lower[:at[0]]))
		lower = lower[:own] + cSuiteWord.ReplaceAllString(lower[own:], " ")
	}
	return executivesOwn.ReplaceAllString(lower, " ")
}

// cutGrades cuts every title word that states one of the grades. "Chief" goes with them: beside an aide it is the executive's.
func cutGrades(text string, grades []string) string {
	masked := []byte(text)
	for _, e := range seniorityTable {
		if !slices.Contains(grades, e.canonical) && e.alias != "chief" {
			continue
		}
		for _, span := range occurrences(text, e.alias) {
			for i := span[0]; i < span[1]; i++ {
				masked[i] = ' '
			}
		}
	}
	text = string(masked)
	// A match takes the character after the word along, so "Directeur/Directrice" needs two passes.
	for slices.Contains(grades, "director") && directorWord.MatchString(text) {
		text = directorWord.ReplaceAllString(text, " ")
	}
	return text
}

// directorWord is the plain director of the languages whose own tables name only the C-suite: German, Dutch, Danish, Portuguese, French, Polish, Croatian, Serbian and Slovenian, compounds included ("Vertriebsdirektor"). It is read after every table, so "Directeur général" and "Generalni direktor" keep the higher grade.
var directorWord = regexp.MustCompile(`(?:^|[^\p{L}])\p{L}*(?:direktor(?:in|ica|ka)?|dyrektor(?:ka)?|direktør|diretora?|directeurs?|directrices?)(?:$|[^\p{L}])`)
