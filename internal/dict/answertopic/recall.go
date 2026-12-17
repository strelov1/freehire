package answertopic

import (
	"slices"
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
// phrasing missing here ("Are you eligible to work...", the British "authorised", "work
// permit") is a question the review screen asks and the resolver never reads, and the attempt
// parks again on every retry.
//
// Every recalling surface (internal/api/atsapply, internal/ai/autofillagent) asks
// Recallable. The review screen keeps the same list in TypeScript
// (web/src/lib/answerBank.ts WORK_AUTHORIZATION_TERMS); a test keeps the two in sync.
var workAuthorizationTerms = []string{
	"authoriz", "authoris", "eligib", "work permit", "permit to work", "right to work",
	"legally entitled to work", "sponsor", "visa",
}

// IsWorkAuthorization reports whether a question asks about the candidate's right to work.
func IsWorkAuthorization(question string) bool {
	lower := strings.ToLower(question)
	return slices.ContainsFunc(workAuthorizationTerms, func(term string) bool {
		return strings.Contains(lower, term)
	})
}

// Recallable reports whether a banked answer may be recalled for this question. A question
// about work authorization is refused whatever the bank holds; see workAuthorizationTerms.
func Recallable(question string) bool {
	return !IsWorkAuthorization(question)
}
