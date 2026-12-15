// Package edulevel resolves free text naming an education level to
// internal/dict/vocab.EducationLevelValues. Like internal/dict/location it exposes
// two entry points over one vocabulary rather than a flag, because the same kind of
// text means different things on the two sides: ForRequirement reads a job posting's
// requirement prose ("Bachelor's degree required"), ForDegree reads a CV's own degree
// field ("BSc", "MSc Computer Science"). The two also resolve several named degrees in
// opposite directions: a posting requires the LOWEST degree it names, a CV holds the HIGHEST.
// Curated matcher, never a model: it resolves explicit signals and emits "" for what it
// cannot place.
package edulevel

import (
	"html"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// Pieces the requirement patterns below share.
const (
	// orNext joins a bare degree to the alternative named after it: "Bachelor or Master's",
	// "Bachelor/Master", "Bachelor, Master, or Doctorate".
	orNext = `(?:\s*[,/]\s*(?:(?:and/)?or\s+)?|\s+(?:and/)?or\s+)(?:an?\s+)?`
	// degreeName is a degree as prose names it, for the rewrites ForRequirement makes before
	// it matches. A final period belongs to a dotted abbreviation ("Ph.D.", "B.Sc."), but after
	// "PhD" or "BSc" it ends the sentence, which must not join the next one ("a PhD. Students
	// will…").
	degreeName = `(?:bachelor|master|ph\.\s?d\.|ph\.?\s?d|doctor(?:ate|al)|undergraduate|graduate|b\.sc\.|b\.?sc|m\.sc\.|m\.?sc|mba)(?:['’]?s)?`
	// degreeList is one degreeName or several joined by a comma, slash or conjunction, each maybe
	// followed by "degree": "PhD, master's, and/or bachelor's", "a bachelor's degree or a
	// master's degree". Whitespace alone joins nothing, so two lines that each name a degree
	// stay two.
	degreeList = degreeName + `(?: degrees?)?(?:(?:\s*[,/&]\s*(?:(?:and/or|and|or|nor)\s+)?|\s+(?:and/or|and|or|nor)\s+)(?:an?\s+)?` +
		degreeName + `(?: degrees?)?)*`
)

// Requirement-text matchers. Bare single-letter abbreviations are excluded:
// "ms"/"m.s" collide with "MS Office"/"MS SQL" and "bs"/"b.s" with everyday
// text in free-running requirement prose, and a bare "master" counts only before a doctorate
// alternative ("Master or PhD"), because "scrum master" is not a degree. The possessive
// admits both apostrophes because a rich-text editor's typographic one is common in
// postings. A bare "bachelor" counts only where it names the degree: before "degree" or
// "of", or beside a higher alternative ("Bachelor or Master's degree", "Degree
// (Bachelor/Master)", "Bachelor, Master, or Doctorate"). Elsewhere it qualifies something
// else ("bachelor-level statistics"), and since the lowest degree wins, reading it would
// lower what the posting requires. Bare "undergraduate" is excluded for the same reason.
var (
	reReqPhD      = regexp.MustCompile(`\b(ph\.?\s?d|phd|doctorate|doctoral)\b`)
	reReqMaster   = regexp.MustCompile(`\b(master['’]?s|master degree|master` + orNext + `(?:ph\.?\s?d|doctor(?:ate|al)?)|m\.?sc|mba|graduate degree)\b`)
	reReqBachelor = regexp.MustCompile(`\b(bachelor['’]?s|bachelor(?:[- ]level)? degree|bachelor of|` +
		`bachelor` + orNext + `(?:master(?:['’]?s)?|m\.?sc|mba|ph\.?\s?d|doctor(?:ate|al)?|graduate)|` +
		`b\.?sc|undergraduate(?:\s*(?:or|/)\s*graduate)? degree)\b`)
	reReqNoDegree = regexp.MustCompile(`\b(no (?:degree|diploma)|degree not required|without a degree|no degree required)\b`)
)

var (
	// reNegatedDegrees finds degrees the posting says it does not ask for, named after the
	// negation ("we do not require a bachelor's degree", "you don't need a bachelor's or
	// master's") or before it ("a bachelor's degree is not a requirement"). A list runs on
	// across a bare comma, as in "we do not require a bachelor's, master's or PhD"; a required
	// degree written right after such a comma is lost with it, which reads too low, never too
	// high.
	reNegatedDegrees = regexp.MustCompile(`\b(?:(?:do(?:es)? not|do(?:es)?n['’]t) (?:require|need)|no need for) (?:an? |any )?` +
		degreeList + `\b|\b` + degreeList + ` (?:is|are)(?: not|n['’]t) (?:a requirement|required|necessary|needed|mandatory)\b`)
	// reStudentDegrees finds degrees that name a kind of student or thesis ("mentor PhD,
	// master's, and/or bachelor's students", "write your master's thesis"). That says who the
	// job works with, or what an enrolled student is writing, never a degree the candidate
	// must hold.
	reStudentDegrees = regexp.MustCompile(`\b` + degreeList + `\s+(?:students?|thesis|theses)\b`)
	// reBothDegrees finds two degrees a posting requires together rather than as alternatives:
	// "both a bachelor's and a master's degree", "bachelor's + official master's". A bare
	// "and" is not enough, since a ladder joins a degree to years with it ("Bachelor's and 5
	// years, or Master's and 3"), and reading too low never shows a false blocker. One word at
	// most may sit between "+" and the second degree, so "+ experience or Master's" stays a
	// pair of alternatives.
	reBothDegrees = regexp.MustCompile(`\bboth (?:an? )?` + degreeName + `(?: degrees?)? and (?:an? )?` + degreeName + `\b|` +
		`\b` + degreeName + `(?: degrees?)? ?\+ ?(?:[a-z]+ )?` + degreeName + `\b`)
	// rePairPhD and rePairMaster classify the degrees in a pair reBothDegrees found. The
	// requirement matchers cannot: the context they need ("master degree", "graduate degree")
	// may lie past the end of the pair.
	rePairPhD    = regexp.MustCompile(`\b(?:ph\.?\s?d|doctor)`)
	rePairMaster = regexp.MustCompile(`\b(?:master|m\.?sc|mba|graduate)`)
)

// ForRequirement resolves a job posting's requirement text to one of
// vocab.EducationLevelValues, or "" when nothing is stated. Of several named degrees the
// lowest wins: a posting names more than one to offer alternatives ("Bachelor's or Master's
// degree", "BSc/MSc", "Bachelor's and 5 years, or Master's and 3"), so the lowest is what it
// requires. Reading the highest showed a Master's blocker to bachelors on such postings. Two
// degrees required together count as the higher one, and a degree the posting says it does
// not need, or one naming students or a thesis, does not count. A named degree wins over a "no degree" phrase (a posting that says
// "Bachelor's or equivalent; no degree required for exceptional candidates" still has a
// degree signal). The text may be HTML-escaped ("Bachelor&#39;s"), as a stored description is.
// The caller is expected to have already isolated required (non-optional) text — see
// internal/job/jobfacts.hardRequirementText, which stays in that package since it depends
// on internal/job/reqextract, a job-layer package this one may not import.
func ForRequirement(text string) string {
	s := strings.ToLower(html.UnescapeString(text))
	s = reNegatedDegrees.ReplaceAllString(s, " ")
	s = reStudentDegrees.ReplaceAllString(s, " ")
	s = reBothDegrees.ReplaceAllStringFunc(s, higherOfPair)
	switch {
	case reReqBachelor.MatchString(s):
		return "bachelor"
	case reReqMaster.MatchString(s):
		return "master"
	case reReqPhD.MatchString(s):
		return "phd"
	case reReqNoDegree.MatchString(s):
		return "none"
	}
	return ""
}

// higherOfPair rewrites two degrees required together to the name of the higher one.
func higherOfPair(pair string) string {
	switch {
	case rePairPhD.MatchString(pair):
		return " phd "
	case rePairMaster.MatchString(pair):
		return " master's "
	}
	return pair
}

// Degree-field matchers, tuned for a CV's own Degree text rather than free-running
// prose. Bare "BS"/"MS"-style forms are safe here in a way they are not for
// ForRequirement: the input is always a dedicated degree field (resumeextract's
// Education.Degree), never a sentence where those letters could mean something
// else. "none" never applies to a candidate's own history — a candidate either has a
// degree that resolves or doesn't — so ForDegree, unlike ForRequirement, never
// returns it.
var (
	reDegPhD      = regexp.MustCompile(`\b(ph\.?\s?d\.?|phd|doctorate|doctoral)\b`)
	reDegMaster   = regexp.MustCompile(`\b(m\.?sc\.?|m\.?s\.?|mba|master(?:['’]s)?(?:\s+degree)?(?:\s+of\s+[a-z]+(?:\s+[a-z]+)*)?)\b`)
	reDegBachelor = regexp.MustCompile(`\b(b\.?sc\.?|b\.?s\.?|bachelor(?:['’]s)?(?:\s+degree)?(?:\s+of\s+[a-z]+(?:\s+[a-z]+)*)?)\b`)
)

// ForDegree resolves a CV's own degree text to one of "bachelor"/"master"/"phd", or
// "" when nothing resolves (a professional certificate, a bare "Diploma", or empty
// text). Checked highest-degree-first: a CV holds the highest degree it names.
func ForDegree(text string) string {
	s := strings.ToLower(text)
	switch {
	case reDegPhD.MatchString(s):
		return "phd"
	case reDegMaster.MatchString(s):
		return "master"
	case reDegBachelor.MatchString(s):
		return "bachelor"
	}
	return ""
}
