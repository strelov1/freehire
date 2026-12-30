package answertopic

import (
	"slices"
	"strconv"
	"strings"
)

// workAuthorizationTerms names a question about being allowed to work somewhere — the one
// kind of screening question a banked answer may never be RECALLED for.
//
// "Are you authorized to work in the country in which this position is located?" folds to
// ONE topic across postings, so a "Yes" banked on a US posting would be re-asserted on a
// Brazilian one. Answering needs the posting's country, which a topic does not carry.
// Narrow in kind: only authorization depends on a fact the bank lacks. Complete in wording:
// internal/api/atsapply parks every question this list matches before it reads the bank, so a
// phrasing missing here ("Are you legally allowed to work...", "Working Rights") is recalled
// from the bank, or answered by the model, like any other question.
//
// Every recalling surface (internal/api/atsapply, internal/ai/autofillagent) asks
// Recallable.
var workAuthorizationTerms = []string{
	"authoriz", "authoris", "eligib", "sponsor", "visa", "work permit",
	"immigration support", "immigration assistance", "immigration case",
	"right to work", "rights to work", "working rights", "work rights", "right to live", "right to reside",
	"permit to work", "permission to work", "permissions to work", "permitted to work in",
	"allowed to work in", "allowed to work here", "legally allowed to work",
	"entitled to work", "entitlement to work",
	"legally work", "legally able to work", "legally available to work",
}

// IsWorkAuthorization reports whether a question asks about the candidate's right to work.
func IsWorkAuthorization(question string) bool {
	lower := strings.ReplaceAll(strings.ToLower(question), "-", " ")
	return slices.ContainsFunc(workAuthorizationTerms, func(term string) bool {
		return strings.Contains(lower, term)
	})
}

// ForPosting keys an answer that holds for one posting only, which is how a question that may
// not be recalled everywhere is still answered: the candidate says it for this job. The ":" never
// survives fold, so the key cannot collide with a topic from Of.
func ForPosting(jobID int64, question string) (string, bool) {
	folded := fold(question)
	if jobID == 0 || folded == "" {
		return "", false
	}
	return "posting:" + strconv.FormatInt(jobID, 10) + ":" + folded, true
}

// Recallable reports whether a banked answer may be recalled for this question. A question
// about work authorization is refused whatever the bank holds; see workAuthorizationTerms.
func Recallable(question string) bool {
	return !IsWorkAuthorization(question)
}
