package userjob

// activeRank is the forward position of each ACTIVE stage, and false for a settled one or
// one outside the vocabulary. It is NOT the index in Stages: accepted, rejected and
// withdrawn follow offer there but are outcomes an application does not pass THROUGH,
// so they have no rank.
//
// A switch rather than a map, so a stage added to Stages fails the exhaustive lint here
// until it is ranked or settled; TestEveryStageIsRankedOrTerminal keeps it one or the
// other. The ranked stages match internal/job/silence's thresholds (a test binds them).
func activeRank(stage Stage) (int, bool) {
	switch stage {
	case StagePreparing:
		return 0, true
	case StageApplied:
		return 1, true
	case StageScreening:
		return 2, true
	case StageResponded:
		return 3, true
	case StageInterview:
		return 4, true
	case StageOffer:
		return 5, true
	case StageAccepted, StageRejected, StageWithdrawn, StageExpired:
		return 0, false
	default:
		return 0, false
	}
}

// IsTerminal reports whether stage is a settled outcome. An automatic advance must never
// move an application out of one (it would resurrect it) nor into one: accepted, rejected
// and withdrawn are the candidate's call, never inferred from mail.
// `expired` is settled too. The candidate sets it, and so does the server once the
// posting closes (SettleClosedApplications). Nothing computes it from a threshold, so
// silence stays the only automatic reading of a quiet employer.
func IsTerminal(stage Stage) bool {
	switch stage {
	case StageAccepted, StageRejected, StageWithdrawn, StageExpired:
		return true
	case StagePreparing, StageApplied, StageScreening, StageResponded, StageInterview, StageOffer:
		return false
	default:
		return false
	}
}

// Forward reports whether an application at `current` may be advanced to `target` automatically.
//
// Strictly forward, and only between active stages. An empty or unranked `current` ranks below
// every stage, so a first classified email can seed the stage. A target that is not an active
// stage — a terminal outcome, or anything unknown — is never an automatic advance.
func Forward(current, target Stage) bool {
	if IsTerminal(current) {
		return false
	}
	next, ok := activeRank(target)
	if !ok {
		return false
	}
	from, _ := activeRank(current)
	return next > from
}

// EmployerMay reports whether an employer's own pipeline move may set the candidate's stage
// from `current` to `target`. `currentByEmployer` is whether the employer set `current`
// themselves (the newest stage event's source).
//
// Unlike Forward, an employer's move is an explicit statement about the application, not an
// inference from mail, so it may settle it: a rejection or a hire is theirs to announce. It
// still never overrides the candidate. A stage the candidate set is moved only forward, and
// one they settled (withdrawn, or an outcome they recorded) is never reopened. A stage the
// employer set is theirs to correct in any direction — a rejection clicked by mistake has to
// be undoable, or the candidate keeps reading a decision nobody made.
func EmployerMay(current Stage, currentByEmployer bool, target Stage) bool {
	if current == target || !ValidStage(target) {
		return false
	}
	if currentByEmployer {
		return true
	}
	if IsTerminal(current) {
		return false
	}
	if IsTerminal(target) {
		return true
	}
	return Forward(current, target)
}
