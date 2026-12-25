// Package userjob holds the per-user job-tracking vocabulary shared by the HTTP
// handler and the contract generator.
package userjob

// Stage is one application stage. The column holding it is free text, so a Stage read from
// the database may still be outside the vocabulary; ValidStage tells.
type Stage string

const (
	StagePreparing Stage = "preparing"
	StageApplied   Stage = "applied"
	StageScreening Stage = "screening"
	StageResponded Stage = "responded"
	StageInterview Stage = "interview"
	StageOffer     Stage = "offer"
	StageAccepted  Stage = "accepted"
	StageRejected  Stage = "rejected"
	StageWithdrawn Stage = "withdrawn"
	StageExpired   Stage = "expired"
)

// Stages is the ordered application-stage vocabulary (active stages then terminal)
// and the single source of truth: the track endpoint validates against it and the
// generated frontend list is emitted from it.
var Stages = []Stage{
	StagePreparing, StageApplied, StageScreening, StageResponded, StageInterview,
	StageOffer, StageAccepted, StageRejected, StageWithdrawn, StageExpired,
}

// ValidStage reports whether s is a known application stage.
func ValidStage(s Stage) bool {
	for _, st := range Stages {
		if st == s {
			return true
		}
	}
	return false
}
