package atsapply

import (
	"strings"

	"github.com/strelov1/freehire/internal/application/autoapply"
)

// PreviewAnswers runs the same deterministic resolution a real submission starts from
// (Resolve, not ResolveWithDrafting; see autoapply.ResolvedPreview) and shapes it for
// display.
//
// The résumé file field is omitted: resolveOne leaves its Value blank (the tailored CV is
// rendered only at submit time) and the drawer shows the CV separately. Any other file
// field (a cover letter) has no resolution path and is reported as pending.
// facts carries what is known about the posting, as Client.resolve does: the preview must
// resolve exactly what the submission will.
func PreviewAnswers(fields []MergedField, answers map[string]string, hasApprovedCV bool, facts ...Facts) autoapply.ResolvedPreview {
	plan := Resolve(fields, answers, hasApprovedCV, facts...)
	byID := make(map[string]MergedField, len(fields))
	for _, f := range fields {
		byID[f.ID] = f
	}

	preview := autoapply.ResolvedPreview{Fields: make([]autoapply.PreviewField, 0, len(plan.Fields))}
	for _, resolved := range plan.Fields {
		f := byID[resolved.ID]
		if f.Kind == "file" {
			continue
		}
		preview.Fields = append(preview.Fields, autoapply.PreviewField{
			AnswerLimits: answerLimits(f),
			ID:           f.ID,
			Label:        questionText(f), Value: answerWording(f, resolved.Value), Options: optionsToPick(f),
		})
	}

	// questionText, not an inline label-or-id: what this screen titles a question is what the
	// candidate answers and what is banked under its topic, so this and matchBankAnswerKey
	// must share one function.
	for _, u := range plan.Unmapped {
		f := byID[u.ID]
		// A banked answer to a choice is mapped onto an option at submission (ResolveWithDrafting).
		_, banked := bankedChoice(f, answers)
		preview.Pending = append(preview.Pending, autoapply.PreviewPending{
			AnswerLimits:          u.AnswerLimits,
			ID:                    f.ID,
			Label:                 questionText(f),
			WillDraftAtSubmission: draftable(f) || banked,
			Options:               u.Options,
		})
	}
	return preview
}

// answerLimits is what a saved answer cannot do for f.
func answerLimits(f MergedField) autoapply.AnswerLimits {
	return autoapply.AnswerLimits{ThisApplicationOnly: isPageConsentBox(f), NeedsFile: f.Kind == "file"}
}

// answerWording is what a person reads for a resolved value: the option's own label, where the
// platform takes a code for it.
func answerWording(f MergedField, value string) string {
	for _, opt := range choices(f) {
		if opt.Value == value {
			return strings.TrimSpace(opt.Label)
		}
	}
	return value
}
