package experience

import (
	"context"
	"errors"

	"github.com/strelov1/freehire/internal/dict/skilltag"
)

// RestoreEntry is one place as an export wrote it, with its achievements in full (context,
// metrics, skills, the label they were exported under). A zero Employment (no company, no
// role) carries achievements that belong to no place.
type RestoreEntry struct {
	Employment Employment
	Atoms      []Atom
}

// Restore loads a previously exported bank — the whole of it or any part — under the same
// rules as Import: places match on (company, role) and only their blanks are filled, an
// achievement already banked under any spelling is skipped, and nothing is ever deleted.
// So a large bank can arrive in several calls, and a repeated call changes nothing.
//
// The label is still derived from the door (author), never taken from the file, with one
// addition: Restore never RAISES standing. An achievement the file declares agent_inferred,
// or labels with anything this package does not know, is banked as agent_inferred whatever
// the door. Otherwise an export → import round trip would launder a model's inference into
// a CV-publishable `manual`. A missing label is the owner's own file speaking, the same as a
// typed-in achievement.
func (s *Store) Restore(ctx context.Context, userID int64, entries []RestoreEntry, author Author, sourceRef string) (ImportResult, error) {
	var result ImportResult
	for _, entry := range entries {
		employmentID, err := s.reconcileEmployment(ctx, userID, entry.Employment, &result)
		if err != nil {
			return result, err
		}
		for _, a := range entry.Atoms {
			atom := Atom{
				EmploymentID: employmentID,
				Claim:        a.Claim,
				Context:      a.Context,
				Metrics:      a.Metrics,
				Skills:       a.Skills,
				Provenance:   ProvenanceFor(restoreAuthor(author, a.Provenance), ""),
				SourceRef:    sourceRef,
			}
			if len(atom.Skills) == 0 {
				// Same reading Import gives a bullet with no asserted skills.
				atom.Skills = skilltag.Parse(atom.Claim, skilltag.WithResumeAcronyms())
			}
			atom.Sanitize()
			if err := atom.Validate(); err != nil {
				if errors.Is(err, ErrEmptyClaim) {
					result.AtomsSkipped++
					continue
				}
				return result, err
			}
			switch _, err := s.insertAtom(ctx, userID, atom); {
			case err == nil:
				result.AtomsCreated++
			case errors.Is(err, ErrAlreadyBanked):
				result.AtomsSkipped++
			default:
				return result, err
			}
		}
	}
	return result, nil
}

// restoreAuthor lowers the door's authorship to AuthorAgent when the file itself says the
// claim is not the candidate's, or says something unreadable. It can only lower.
func restoreAuthor(door Author, declared Provenance) Author {
	if declared == "" || (declared.Valid() && declared.Publishable()) {
		return door
	}
	return AuthorAgent
}
