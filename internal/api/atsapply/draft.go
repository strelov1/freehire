package atsapply

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/candidate/coverletter"
	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// Drafter drafts a free-text answer for one question, grounded in grounding. ok is false
// when nothing groundable exists; that is not an error, the question parks instead of
// getting an invented answer.
type Drafter interface {
	Draft(ctx context.Context, question MergedField, grounding GroundingContext) (answer string, ok bool, err error)
}

// LetterReader reads a candidate's already-drafted cover letter for one job.
// *coverletter.Store satisfies it; a nil *Stored means no letter yet, as in Store.Get.
type LetterReader interface {
	Get(ctx context.Context, userID, jobID int64) (*coverletter.Stored, error)
}

// coverLetterAnswer returns the candidate's existing letter for (userID, jobID) as a ready
// answer. ok is false when there is none, its body is blank, or the read fails (that
// degrades to drafting, like buildGroundingContext).
func coverLetterAnswer(ctx context.Context, letters LetterReader, userID, jobID int64) (answer string, ok bool) {
	stored, err := letters.Get(ctx, userID, jobID)
	if err != nil {
		log.Printf("atsapply: read cover letter for user %d job %d: %v — falling back to the generic drafter", userID, jobID, err)
		return "", false
	}
	if stored == nil || strings.TrimSpace(stored.Body) == "" {
		return "", false
	}
	return stored.Body, true
}

// answerFor prefers the candidate's existing cover letter over drafter for a
// cover-letter-semantic free-text field, and falls through to drafter otherwise. A
// select/radio the label heuristic matches also falls through: letter prose never equals
// an option label.
func answerFor(ctx context.Context, f MergedField, drafter Drafter, grounding GroundingContext, letters LetterReader, userID, jobID int64) (answer string, ok bool, err error) {
	if letters != nil && (f.Kind == "text" || f.Kind == "textarea") && isCoverLetterTextField(f) {
		if answer, ok := coverLetterAnswer(ctx, letters, userID, jobID); ok {
			return answer, true, nil
		}
	}
	return drafter.Draft(ctx, f, grounding)
}

// draftable reports whether a field may be drafted: required, labeled (an unlabeled field
// cannot be verified non-sensitive, so it fails closed), a free-text or single-choice kind
// (never file or checkbox_group), not sensitive, not a geography question (geography.go),
// which parks as unverifiable, and not a field only the page names (MergedField.PageOnly).
func draftable(f MergedField) bool {
	if !f.Required || f.Label == "" || f.PageOnly {
		return false
	}
	// Whether this posting's pay, place or date suits them is theirs to say, not a model's.
	if _, _, yesNo := plainYesNo(f); yesNo && yesNoIsAboutOnePosting(questionText(f)) {
		return false
	}
	switch f.Kind {
	case "text", "textarea", "select", "number":
	default:
		return false
	}
	// A select with no captured options (Manatal's nationalities, languages and industries,
	// which its page loads from elsewhere) takes any text in matchOption, so a drafted answer
	// would reach the form unchecked against what it offers.
	if f.Kind == "select" && len(f.Options) == 0 {
		return false
	}
	// isWorkModeLabel with it: a relocation or on-site ask parks unless the candidate's stated
	// preferences answer it (standard.go). The model must not turn it into a "Yes".
	return !isSensitiveLabel(f.Label) && !isGeographyLabel(f.Label) && !isStandardLabel(f.Label) &&
		!isManatalStatedOnly(f)
}

// isManatalStatedOnly reports a Manatal field that only the candidate's own statement may
// answer, so neither drafting path offers it to the model. Both are refused by id: tenants
// relabel them ("Expected CTC", "Available from") past every label rule. A drafted bare salary
// would be read in the currency and pay period its selects start on (salary_units.go), and a
// model mapping a stated "14 days" onto the notice-period select would pick a duration the
// candidate never gave.
func isManatalStatedOnly(f MergedField) bool {
	return applyform.ManatalSalaryFields[f.ID] || f.ID == applyform.ManatalNoticePeriodID
}

// bankedChoice returns the answer the candidate banked for an option field when that answer
// is what Resolve tried and it named no option verbatim: a person types "about 3 years",
// the form offers "2 to 4 years". A typed fact that answers the field first is left alone,
// and an unlabeled or sensitive question never reaches the model even to map the candidate's
// own words: an unlabeled one cannot be verified non-sensitive, as in draftable.
func bankedChoice(f MergedField, answers map[string]string) (string, bool) {
	if len(f.Options) == 0 || f.Label == "" || isSensitiveLabel(f.Label) || isStandardLabel(f.Label) || isManatalStatedOnly(f) ||
		isPageConsentBox(f) {
		return "", false
	}
	bankKey, ok := matchBankAnswerKey(f)
	if !ok {
		return "", false
	}
	value, stated := firstStated(answers, withoutOtherPayPeriods(f, answers, answerKeysFor(f)))
	if !stated || value != strings.TrimSpace(answers[bankKey]) || YesNoForOnePosting(f.Label, value) {
		return "", false
	}
	return value, true
}

// ResolveWithDrafting runs the deterministic Resolve pass, then offers drafter the
// required, non-sensitive, free-text-or-single-choice fields it left unmapped. A drafted
// answer is checked against the field's options like a deterministic one (matchOption);
// no match still parks.
//
// A nil drafter returns the deterministic Plan unchanged. A non-nil letters makes
// cover-letter fields prefer the candidate's existing letter for (userID, jobID);
// userID/jobID are used only for that lookup.
func ResolveWithDrafting(ctx context.Context, fields []MergedField, answers map[string]string, drafter Drafter, grounding GroundingContext, hasApprovedCV bool, letters LetterReader, userID, jobID int64, facts ...Facts) (Plan, error) {
	plan := Resolve(fields, answers, hasApprovedCV, facts...)
	if drafter == nil {
		return plan, nil
	}

	byID := make(map[string]MergedField, len(fields))
	for _, f := range fields {
		byID[f.ID] = f
	}

	stillUnmapped := make([]autoapply.UnmappedField, 0, len(plan.Unmapped))
	for _, u := range plan.Unmapped {
		f, known := byID[u.ID]
		// The candidate already answered this choice in their own words: map those words onto
		// an offered option, grounded on that answer alone. Never drafted from the experience
		// bank instead — that could contradict what they said.
		if banked, ok := bankedChoice(f, answers); ok {
			picked, drafted, err := drafter.Draft(ctx, f, GroundingContext{Atoms: []experience.Atom{{
				Claim: fmt.Sprintf("Asked %q, the candidate answered: %s", questionText(f), banked),
			}}})
			if err != nil {
				return Plan{}, fmt.Errorf("map banked answer for %q: %w", f.ID, err)
			}
			if value, matched := matchOption(f, picked); drafted && matched {
				plan.Fields = append(plan.Fields, ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value})
			} else {
				stillUnmapped = append(stillUnmapped, u)
			}
			continue
		}
		if !known || !draftable(f) {
			stillUnmapped = append(stillUnmapped, u)
			continue
		}

		answer, ok, err := answerFor(ctx, f, drafter, grounding, letters, userID, jobID)
		if err != nil {
			return Plan{}, fmt.Errorf("draft %q: %w", f.ID, err)
		}
		if !ok {
			stillUnmapped = append(stillUnmapped, u)
			continue
		}

		value, matched := matchOption(f, answer)
		if !matched {
			stillUnmapped = append(stillUnmapped, u)
			continue
		}
		plan.Fields = append(plan.Fields, ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value})
	}
	plan.Unmapped = stillUnmapped
	return plan, nil
}
