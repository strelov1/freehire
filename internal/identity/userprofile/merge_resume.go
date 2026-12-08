package userprofile

import (
	"context"
	"errors"
	"slices"

	"github.com/strelov1/freehire/internal/dict/vocab"
)

// ResumeMerge is what MergeResume added to the profile, for the caller to report.
type ResumeMerge struct {
	AddedSkills            int `json:"added_skills"`
	AddedSpecializations   int `json:"added_specializations"`
	DroppedSpecializations int `json:"dropped_specializations"`
}

// MergeResume folds what an uploaded CV says (its categories, skills and grade) into the
// profile, the way the profile page's own upload does: new roles and skills are appended up to
// their caps, nothing the user saved is changed or removed, and an avoided skill stays avoided.
// A user with no profile gets one made from the CV, its grade as the one seniority; an existing
// profile's seniorities are the user's choice and are left alone.
//
// Values outside the vocabularies are skipped, never refused: the dictionaries produce them,
// not the user. Read-merge-write like MergeSkills, retried on a lost race.
func (s *Service) MergeResume(ctx context.Context, userID int64, specializations, skills []string, seniority string) (ResumeMerge, error) {
	var res ResumeMerge
	var err error
	for attempt := 0; attempt < mergeSkillsMaxAttempts; attempt++ {
		res, err = s.mergeResumeOnce(ctx, userID, knownSpecializations(specializations), skills, seniority)
		if !errors.Is(err, ErrConflict) {
			return res, err
		}
	}
	return res, err
}

func (s *Service) mergeResumeOnce(ctx context.Context, userID int64, specializations, skills []string, seniority string) (ResumeMerge, error) {
	profile, err := s.repo.Get(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		specs, dropped := appendSpecializations(nil, specializations)
		merged, _ := mergeSkills(nil, skills, nil)
		var levels []string
		if slices.Contains(vocab.SeniorityValues, seniority) {
			levels = []string{seniority}
		}
		_, err := s.CreateIfAbsent(ctx, userID, specs, merged, levels, nil, nil, nil)
		return ResumeMerge{AddedSkills: len(merged), AddedSpecializations: len(specs), DroppedSpecializations: dropped}, err
	}
	if err != nil {
		return ResumeMerge{}, err
	}

	specs, dropped := appendSpecializations(profile.Specializations, specializations)
	merged, _ := mergeSkills(profile.Skills, skills, profile.ExcludedSkills)
	res := ResumeMerge{
		AddedSkills:            len(merged) - len(profile.Skills),
		AddedSpecializations:   len(specs) - len(profile.Specializations),
		DroppedSpecializations: dropped,
	}
	if res.AddedSkills == 0 && res.AddedSpecializations == 0 {
		return res, nil
	}
	return res, s.writeMerged(ctx, userID, profile, specs, merged)
}

// writeMerged stores a merge computed from profile: guarded on its updated_at, so a Save that
// landed since the read is never overwritten (ErrConflict asks the caller to re-read).
func (s *Service) writeMerged(ctx context.Context, userID int64, profile Profile, specs, skills []string) error {
	if profile.UpdatedAt == nil {
		// No version to guard on, so write unconditionally. The real Repository always sets
		// UpdatedAt (NOT NULL); only fakes leave it nil.
		_, err := s.repo.Upsert(ctx, userID, specs, skills, profile.Seniorities, profile.ExcludedSkills, profile.ExcludedSources, profile.JobLanguages, profile.LocationPreferences)
		return err
	}
	_, err := s.repo.UpsertIfUnchanged(ctx, userID, specs, skills, profile.Seniorities, profile.ExcludedSkills, profile.ExcludedSources, profile.JobLanguages, profile.LocationPreferences, *profile.UpdatedAt)
	return err
}

// knownSpecializations keeps the categories a profile may hold, in order, once each.
func knownSpecializations(in []string) []string {
	out := make([]string, 0, len(in))
	for _, spec := range in {
		if spec != vocab.RetiredCategoryManagement && slices.Contains(vocab.CategoryValues, spec) && !slices.Contains(out, spec) {
			out = append(out, spec)
		}
	}
	return out
}

// appendSpecializations appends the incoming roles the profile lacks, up to
// MaxSpecializations, and counts the ones the cap left out (web's capSpecializations).
func appendSpecializations(held, incoming []string) ([]string, int) {
	out := slices.Clone(held)
	dropped := 0
	for _, spec := range incoming {
		switch {
		case slices.Contains(out, spec):
		case len(out) < MaxSpecializations:
			out = append(out, spec)
		default:
			dropped++
		}
	}
	return out, dropped
}
