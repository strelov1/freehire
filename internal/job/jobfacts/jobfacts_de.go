package jobfacts

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// internshipStated reports whether the title or body names this role itself as
// a trainee role. The title's trainee words count as they stand; in the body a
// hit covered by a German non-role context (the "intern" adverb, or a trainee
// word inside an experience phrase) does not count, so a regular German posting
// whose benefits say "intern aufzusteigen" is not an internship.
func internshipStated(t, s string) bool {
	if traineeTitleMatch(t) || frenchTraineeTitle(t) ||
		reTraineeTitlePL.MatchString(t) || reTraineeTitleBCS.MatchString(t) {
		return true
	}
	desc := strings.TrimPrefix(s, t+"\n")
	return traineeBodyStated(desc) || reTraineeBodyFR.MatchString(s)
}

// traineeTitleMatch reports whether a title carries a trainee word that ends
// the word in any alphabet: RE2's \b is ASCII-only, so a Czech continuation
// ("praktikantům") would otherwise pass as a German trainee word.
func traineeTitleMatch(t string) bool {
	for _, m := range reInternship.FindAllStringIndex(t, -1) {
		if traineeWordEnds(t, m) {
			return true
		}
	}
	return false
}

// traineeWordEnds reports whether the match m is followed by a non-letter or
// the end of s, in Unicode terms.
func traineeWordEnds(s string, m []int) bool {
	if m[1] >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[m[1]:])
	return !unicode.IsLetter(r)
}

// traineeBodyStated reports whether a trainee word in the body names this role,
// skipping hits the German non-role phrases cover.
func traineeBodyStated(desc string) bool {
	hits := reInternship.FindAllStringIndex(desc, -1)
	if len(hits) == 0 {
		return false
	}
	internal := reInternInternalDE.FindAllStringIndex(desc, -1)
	// The two experience scans run separately so their spans may overlap: in
	// "Erfahrungen durch Praktika oder Werkstudentenjobs" the first trainee word
	// is covered by the experience phrase and the second by the pair.
	experience := reTraineeExperienceDE.FindAllStringIndex(desc, -1)
	pair := reTraineePairDE.FindAllStringIndex(desc, -1)
	single := reTraineeSingleDE.FindAllStringIndex(desc, -1)
	// A supervision span counts only when the trainee is the supervised
	// object: in "Du betreust Kunden als Werkstudent" the object is the
	// customers and the trainee word names the subject's own role, so the
	// check is whether "als" introduces a trainee word (a staff role it
	// names, "als Teamleiter", does not give the span away).
	var supervise [][]int
	for _, m := range reTraineeSuperviseDE.FindAllStringIndex(desc, -1) {
		if !reAlsTraineeDE.MatchString(desc[m[0]:m[1]]) {
			supervise = append(supervise, m)
		}
	}
	for _, m := range hits {
		if !traineeWordEnds(desc, m) {
			continue
		}
		if spanCovered(m, internal) || spanCovered(m, experience) || spanCovered(m, pair) ||
			spanCovered(m, single) || spanCovered(m, supervise) {
			continue
		}
		return true
	}
	return false
}

// InternshipBoilerplateOnly reports whether a stored internship is carried only
// by a trainee word the matcher no longer counts for this role: a German
// "intern" adverb or an experience-phrase praktik*/werkstudent* mention. A
// stored internship with no trainee word in the text at all is not boilerplate
// — an ATS stated it and the body simply never repeats it.
func InternshipBoilerplateOnly(title, description string) bool {
	t, s := employmentText(title, description)
	// EmploymentType is the whole matcher (it also reads the Polish trainee
	// phrases internshipStated does not), so a posting it still calls an
	// internship is not carried by the German phrases alone.
	if internshipStated(t, s) || EmploymentType(title, description) == "internship" {
		return false
	}
	return reInternship.MatchString(s)
}
