package userjob

// Group is the coarse state the board shows as a column and the funnel as a band;
// Stages are the fine state inside it. An application is in exactly one group, but the
// group alone does not determine the stage, so dropping a card into Closed must ask
// which outcome applies.
//
// TestEveryStageBelongsToExactlyOneGroup keeps this the only membership table.
type Group struct {
	// ID is the stable key. The generated frontend contract keys off it, so it is not a label.
	ID string
	// Label is the one text a person reads for this group, on the board and funnel alike.
	Label string
	// Stages are the vocabulary members, in pipeline order.
	Stages []Stage
}

// Groups is the stage→group membership, in pipeline order.
// Groups is the stage→group membership, in pipeline order.
//
// `closed` holds all three settled outcomes: separate columns would be almost always
// empty. The card keeps its own stage label.
var Groups = []Group{
	{ID: "preparing", Label: "Preparing", Stages: []Stage{StagePreparing}},
	{ID: "applied", Label: "Applied", Stages: []Stage{StageApplied, StageScreening, StageResponded}},
	{ID: "interview", Label: "Interview", Stages: []Stage{StageInterview}},
	{ID: "offer", Label: "Offer", Stages: []Stage{StageOffer}},
	{ID: "closed", Label: "Closed", Stages: []Stage{StageAccepted, StageRejected, StageWithdrawn, StageExpired}},
}

// GroupOf reports the group a stage belongs to, or "" for a stage outside the vocabulary.
//
// Unknown reports nothing rather than falling back to `applied`: an unplaceable stage
// is not evidence the employer went quiet, which the board's silence badge reads from
// the applied group.
func GroupOf(stage Stage) string {
	for _, g := range Groups {
		for _, s := range g.Stages {
			if s == stage {
				return g.ID
			}
		}
	}
	return ""
}

// Label reports the one text a person reads for a stage, or "" for one outside the vocabulary.
//
// Spelled out rather than title-cased from the key: these are the product's words and
// deriving them would leave no place to change one. Lives here so the in-app
// assistant, which bypasses Fiber, can see it. A switch rather than a map, so a stage
// added to the vocabulary without a label fails the exhaustive lint.
func Label(stage Stage) string {
	switch stage {
	case StagePreparing:
		return "Preparing"
	case StageApplied:
		return "Applied"
	case StageScreening:
		return "Screening"
	case StageResponded:
		return "Responded"
	case StageInterview:
		return "Interview"
	case StageOffer:
		return "Offer"
	case StageAccepted:
		return "Accepted"
	case StageRejected:
		return "Rejected"
	case StageWithdrawn:
		return "Withdrawn"
	case StageExpired:
		return "Expired"
	default:
		return ""
	}
}
