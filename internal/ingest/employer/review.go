package employer

import "github.com/strelov1/freehire/internal/job/logodomain"

// ReviewReason explains why a claim is in the moderator queue.
type ReviewReason string

const (
	// ReviewUnknownWebsite: the catalogue holds no usable website for the company.
	ReviewUnknownWebsite ReviewReason = "unknown_website"
	// ReviewDomainMismatch: the confirmed work email sits on another domain than the
	// company's known website.
	ReviewDomainMismatch ReviewReason = "domain_mismatch"
	// ReviewAcademicDomain: the domains match, but an academic domain proves enrolment,
	// not the authority to hire (isAcademicDomain).
	ReviewAcademicDomain ReviewReason = "academic_domain"
	// ReviewManual: the domains match today, so nothing but a moderator's decision keeps the
	// claim pending. A claim never lands in the queue for this reason — ConfirmClaim
	// activates on a match — but a read does not activate one either, so a claim whose
	// website was filled in after confirmation stays listed under it.
	ReviewManual ReviewReason = "manual_review"
)

// PendingAccount is what Repository.ListPending reads: a pending, email-confirmed Account
// plus the catalogue's current website for its company ("" when it has no companies row
// or no usable one). A read model only — it carries no review reason, which the service
// derives (ListPendingClaims) and no repository fills in.
type PendingAccount struct {
	Account
	Website string
}

// PendingClaim is a moderator-queue row: a PendingAccount with the reason it is still pending.
type PendingClaim struct {
	PendingAccount
	ReviewReason ReviewReason
}

// reviewReasonOf explains the current domain check — the same one ConfirmClaim runs — not
// a historical verification attempt. Every input gets a reason; ReviewManual means the
// check would activate the claim today.
func reviewReasonOf(website, workEmail string) ReviewReason {
	knownDomain := logodomain.Domain(website)
	workDomain := emailDomain(workEmail)
	switch {
	case knownDomain == "":
		return ReviewUnknownWebsite
	case knownDomain != workDomain:
		return ReviewDomainMismatch
	case isAcademicDomain(workDomain):
		return ReviewAcademicDomain
	default:
		return ReviewManual
	}
}

// domainVerified reports whether the work email's domain proves the claim, which is what
// lets ConfirmClaim activate it: the company's known website is on that domain and it is
// not an academic one. Read off reviewReasonOf on purpose — the one check both the queue's
// explanation and this decision come from, so they cannot disagree.
func domainVerified(website, workEmail string) bool {
	return reviewReasonOf(website, workEmail) == ReviewManual
}
