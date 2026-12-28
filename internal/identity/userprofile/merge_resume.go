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

// FillFromTitle names the role of a profile that names none from the CV's latest job title: its
// categories, and its grade when the profile states no level either. It reports whether it wrote.
//
// It runs after the CV is parsed, seconds after MergeResume, which reads only the top of the
// document. A profile that names a role or follows exact titles is the user's choice and is left
// alone, an empty level included: beside a chosen role it means any level. A user with no profile
// gets none.
func (s *Service) FillFromTitle(ctx context.Context, userID int64, specializations []string, seniority string) (bool, error) {
	specs, _ := appendSpecializations(nil, knownSpecializations(specializations))
	if len(specs) == 0 {
		return false, nil
	}
	var err error
	for attempt := 0; attempt < mergeSkillsMaxAttempts; attempt++ {
		var filled bool
		filled, err = s.fillFromTitleOnce(ctx, userID, specs, seniority)
		if !errors.Is(err, ErrConflict) {
			return filled, err
		}
	}
	return false, err
}

func (s *Service) fillFromTitleOnce(ctx context.Context, userID int64, specs []string, seniority string) (bool, error) {
	profile, err := s.repo.Get(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(profile.Specializations) > 0 || len(profile.Titles) > 0 {
		return false, nil
	}
	if len(profile.Seniorities) == 0 && slices.Contains(vocab.SeniorityValues, seniority) {
		profile.Seniorities = []string{seniority}
	}
	if err := s.writeMerged(ctx, userID, profile, specs, profile.Skills); err != nil {
		return false, err
	}
	return true, nil
}

// writeMerged stores a merge computed from profile: guarded on its updated_at, so a Save that
// landed since the read is never overwritten (ErrConflict asks the caller to re-read).
func (s *Service) writeMerged(ctx context.Context, userID int64, profile Profile, specs, skills []string) error {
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
