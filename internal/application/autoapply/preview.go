package autoapply

import "context"

// AnswerLimits says what a saved answer cannot do for a question.
type AnswerLimits struct {
	// ThisApplicationOnly marks a consent box only the posting's page draws. Its words are the
	// employer's and another employer may use the same ones, so an answer to it is never reused.
	ThisApplicationOnly bool `json:"this_application_only,omitempty"`
	// NeedsFile marks an upload, which no saved text can fill.
	NeedsFile bool `json:"needs_file,omitempty"`
}

// PreviewField is one resolved question/answer pair, shaped for a candidate to read.
type PreviewField struct {
	AnswerLimits
	// ID is UnmappedField's: some forms say what they take by a field's id alone.
	ID    string `json:"id,omitempty"`
	Label string `json:"label"`
	Value string `json:"value"`
	// Options are UnmappedField's, kept so a correction is picked from the same choices.
	Options []string `json:"options,omitempty"`
}

// PreviewPending is a required question a preview has no answer for yet.
// WillDraftAtSubmission distinguishes "the real submission will draft one for you" from
// "nothing here can answer this". A preview never calls a Drafter itself (no LLM spend for an
// unapproved attempt); it only reports whether the field is eligible for drafting, by the same
// check the real submission's drafting pass applies.
type PreviewPending struct {
	AnswerLimits
	ID                    string `json:"id,omitempty"`
	Label                 string `json:"label"`
	WillDraftAtSubmission bool   `json:"will_draft_at_submission"`
	// Options are UnmappedField's.
	Options []string `json:"options,omitempty"`
}

// ResolvedPreview is the candidate-facing snapshot of what an unattended submission would
// send: the answers it already has, and the questions it does not. It is computed once,
// before the candidate reviews an attempt, and persisted verbatim, never recomputed when they
// open it.
//
// Defined here rather than in internal/api/atsapply (which computes it) because this package
// may not import atsapply: the api block sits above application in the layering table.
type ResolvedPreview struct {
	Fields  []PreviewField   `json:"fields"`
	Pending []PreviewPending `json:"pending,omitempty"`
}

// AsksCandidate reports whether a pending question needs the candidate's own answer, one
// the submission will not draft from their CV.
func (p ResolvedPreview) AsksCandidate() bool {
	for _, q := range p.Pending {
		if !q.WillDraftAtSubmission {
			return true
		}
	}
	return false
}

// ReasonJobClosed is the reason both a SidecarResult and a PreviewResult carry when the
// board reported the posting closed. The submit pass has StatusJobClosed for it; the
// preview pass has only this string, so the two sides must share the one spelling.
const ReasonJobClosed = "posting_closed"

// PreviewResult is what a PreviewSidecar returns for one attempt.
type PreviewResult struct {
	Preview ResolvedPreview
	// Parked is set when the attempt's form cannot be previewed at all (a captcha-gated
	// provider, an unscannable page): the outcome StatusParked describes for a real submission.
	Parked bool
	Reason string
}

// PreviewSidecar resolves what an unattended submission would currently send, without
// submitting anything and without spending an LLM call. The real implementation is
// internal/api/atsapply's PreviewClient; tests use a fake.
type PreviewSidecar interface {
	Preview(ctx context.Context, c Claimed, answers map[string]string) (PreviewResult, error)
}
