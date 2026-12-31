package classify

import (
	"html"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/dict/wordmatch"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// descriptionSeniorityPhrases maps a seniority grade to intent-anchored phrases that signal it in a job description, checked highest grade first (mirroring seniorityOrder). Tuned for PRECISION in long prose: a bare "senior"/"lead"/"head of"/"staff" matches incidental text ("senior management", "lead the team", "our staff"), so every phrase anchors an unambiguous grade statement. An executive title in prose is usually the boss, so executiveHire reads those. Word boundaries keep "as a lead" off "as a leading provider". The detector emits nothing on a weak signal and never infers a grade from a years figure.
var descriptionSeniorityPhrases = []struct {
	grade   string
	phrases []string
}{
	{"c_level", []string{"c-level position", "c-level role"}},
	{"principal", []string{
		"principal engineer", "principal developer", "principal architect",
		"principal scientist", "principal consultant", "principal position", "principal role",
	}},
	{"staff", []string{
		"staff engineer", "staff developer", "staff software engineer",
		"staff position", "staff role",
	}},
	{"lead", []string{
		"lead role", "lead position", "looking for a lead", "hiring a lead",
		"seeking a lead", "tech lead", "technical lead", "team lead position", "team lead role",
	}},
	{"senior", []string{
		"senior-level", "senior position", "senior role",
		"looking for a senior", "hiring a senior", "seeking a senior",
	}},
	{"middle", []string{
		"mid-level", "intermediate-level",
	}},
	{"junior", []string{
		"entry-level", "entry level", "junior position", "junior role",
		"junior-level", "graduate position", "new grad",
	}},
	{"intern", []string{
		"internship", "intern position", "intern role", "trainee position", "trainee role",
	}},
}

// executiveHire is the executive a posting says it hires: "looking for a Director of Sales to run ...". Any other executive in the prose is the boss ("reporting to the VP of Sales") or a requirement ("experience as a Vice President").
var executiveHire = regexp.MustCompile(`\b(?:(?:looking for|seeking|hiring) an?|(?:as|be) our|join(?:ing)? (?:us|our team) as(?: an?| the)?) ((?:(?:associate|senior|sr\.?|executive|group|global|regional) )*(?:director|vice president|vp|head of|chief)\b[^.;!?<\n]*?)(?:$|[.;!?<\n]| (?:to|who|that|with|alongside|under|directly|reporting|supporting|assisting|advising)\b)`)

// hiringExperience is "hiring" or "seeking" as something the candidate has done, which names nobody the posting hires.
var hiringExperience = regexp.MustCompile(`\bexperience(?: in)? (?:hiring|seeking)\b`)

// hiredExecutive is the grade of the executive a lowercased description hires. The title's own rules read it: a director of photography, a director's assistant and a chief engineer are none.
func hiredExecutive(lower string) string {
	lower = hiringExperience.ReplaceAllString(lower, "experience")
	for _, hire := range executiveHire.FindAllStringSubmatch(lower, -1) {
		if grade := matchSeniority(hire[1]); slices.Contains(executiveGrades, grade) {
			return grade
		}
	}
	return ""
}

// descriptionNonTechPhrases maps a confidently non-technical category to role-statement phrases, checked in order (first match wins). Tuned for PRECISION like the seniority phrases: a bare "sales"/"support" matches incidental text ("work with our sales team"), so every phrase is a full role noun. Anchors that could shadow a technical role are absent: no loose "hiring a sales" (it would fire on "sales engineer"), and the manager phrases name only back-office roles, never engineering/product/project/data manager. Each manager phrase resolves the function it names, as the title dictionary files it ("Office Manager" is `operations`, "HR Manager" `hr`); "general manager" names no function and is absent. Values are vocab.NonTechCategories members.
var descriptionNonTechPhrases = []struct {
	category string
	phrases  []string
}{
	{"sales", []string{
		"sales representative", "sales development representative",
		"account executive", "business development representative",
		"inside sales representative",
	}},
	{"marketing", []string{
		"marketing manager", "marketing specialist", "content marketing manager",
		"digital marketing manager", "growth marketing manager",
		"social media manager", "brand manager", "seo specialist",
	}},
	{"support", []string{
		"customer support representative", "customer support specialist",
		"customer success manager", "customer success specialist",
		"support representative",
		// No help desk phrase: the help desk is `it_support`, a technical category,
		// and this detector resolves only non-technical ones.
	}},
	{"operations", []string{"office manager", "operations manager"}},
	{"hr", []string{"hr manager"}},
}

// NonTechFromDescription derives a confidently non-technical category (vocab.NonTechCategories) from a job description's prose, "" when no anchored role statement is present. A technical role yields "". It is the lowest-priority category source (after the structured signal and the title dictionary): it only fills a category the title left empty, feeding the AI-enrichment cost gate without risking a technical job's enrichment.
func NonTechFromDescription(desc string) string {
	lower := strings.ToLower(desc)
	for _, c := range descriptionNonTechPhrases {
		for _, p := range c.phrases {
			if wordmatch.Contains(lower, p, wordmatch.UnicodeBoundary) {
				return c.category
			}
		}
	}
	return ""
}

// SeniorityFromDescription derives a seniority grade from a job description's prose,
// returning "" when no anchored grade statement is present. It is the lower-priority
// seniority source (after the title dictionary), so it only fills a value the title
// left empty. Values are from vocab.SeniorityValues. An entry grade a mentoring verb
// governs is passed over (notMentored).
func SeniorityFromDescription(desc string) string {
	lower := strings.ToLower(desc)
	if grade := hiredExecutive(lower); grade != "" {
		return grade
	}
	for _, g := range descriptionSeniorityPhrases {
		boundary := wordmatch.UnicodeBoundary
		if g.grade == "junior" || g.grade == "intern" {
			boundary = notMentored
		}
		for _, p := range g.phrases {
			if wordmatch.Contains(lower, p, boundary) {
				return g.grade
			}
		}
	}
	return ""
}

// mentorVerbs are the words that make an entry grade the people a role looks after rather than the role itself ("serves as a guide and mentor for junior-level software development engineers" is not a junior role). Every senior posting that mentors says so, so the guard reads only the two entry grades.
var mentorVerbs = []string{
	// No "mentorship": the noun is a benefit the role receives ("we offer mentorship in
	// this entry-level position"), not a role it plays.
	"mentor", "mentors", "mentoring", "mentored",
	"coach", "coaches", "coaching", "coached",
	"guide", "guides", "guiding", "guided",
	"supervise", "supervises", "supervising", "supervised",
	"teach", "teaches", "teaching", "taught",
}

// mentorWindow is how far before a grade phrase a mentoring verb still governs it.
const mentorWindow = 40

// clauseBreaks end the stretch a mentoring verb governs: sentence punctuation, a line
// break, and the block-level tags a list item or paragraph opens and closes with. An
// inline tag ("mentor <strong>junior-level</strong> engineers") is not one.
var clauseBreaks = []string{".", ";", "!", "?", "\n", "<li", "</li", "<p", "</p", "<br", "<div", "</div"}

// notMentored is wordmatch.UnicodeBoundary that also refuses a match a mentoring verb
// governs: one within mentorWindow bytes before it, with no clauseBreaks between them.
func notMentored(s string, start, end int) bool {
	if !wordmatch.UnicodeBoundary(s, start, end) {
		return false
	}
	lo := max(0, start-mentorWindow)
	for lo > 0 && wordByte(s[lo-1]) { // never start the window inside a word
		lo--
	}
	// Decoded first, so an entity's own semicolon ("mentor&nbsp;junior-level") is not
	// taken for a clause break.
	before := html.UnescapeString(s[lo:start])
	for _, b := range clauseBreaks {
		if i := strings.LastIndex(before, b); i >= 0 {
			before = before[i+len(b):]
		}
	}
	for _, v := range mentorVerbs {
		if wordmatch.Contains(before, v, wordmatch.UnicodeBoundary) {
			return false
		}
	}
	return true
}

// wordByte reports whether b can sit inside a word: an ASCII letter or digit, or a byte
// of a multi-byte rune. Anything else (a space, the "&" and ";" of an entity) ends one.
func wordByte(b byte) bool {
	return b >= 0x80 || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
