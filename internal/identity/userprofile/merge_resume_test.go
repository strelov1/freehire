package userprofile_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/identity/userprofile"
)

// A CV uploaded by someone with no profile yet makes one: its roles, its skills, its grade.
func TestMergeResume_CreatesProfileWhenNone(t *testing.T) {
	repo := &fakeRepo{getErr: userprofile.ErrNotFound}
	res, err := userprofile.New(repo).MergeResume(context.Background(), 7,
		[]string{"backend", "not_a_category", "backend"}, []string{"Go", "postgresql"}, "senior")
	if err != nil {
		t.Fatalf("MergeResume: %v", err)
	}
	if !repo.upsertCalled {
		t.Fatal("no profile was created")
	}
	if got := strings.Join(repo.upserted.Specializations, ","); got != "backend" {
		t.Errorf("Specializations = %q, want backend (unknown and repeated roles skipped)", got)
	}
	if got := strings.Join(repo.upserted.Skills, ","); got != "go,postgresql" {
		t.Errorf("Skills = %q, want go,postgresql", got)
	}
	if got := strings.Join(repo.upserted.Seniorities, ","); got != "senior" {
		t.Errorf("Seniorities = %q, want senior", got)
	}
	if res != (userprofile.ResumeMerge{AddedSkills: 2, AddedSpecializations: 1}) {
		t.Errorf("result = %+v", res)
	}
}

// An unresolved grade creates a profile with no seniority rather than a guess.
func TestMergeResume_CreatesWithoutUnknownSeniority(t *testing.T) {
	repo := &fakeRepo{getErr: userprofile.ErrNotFound}
	if _, err := userprofile.New(repo).MergeResume(context.Background(), 7, nil, []string{"go"}, ""); err != nil {
		t.Fatalf("MergeResume: %v", err)
	}
	if len(repo.upserted.Seniorities) != 0 {
		t.Errorf("Seniorities = %v, want none", repo.upserted.Seniorities)
	}
}

// An existing profile gains the CV's new roles and skills; what the user saved, their
// seniorities and avoided skills included, is kept as it was.
func TestMergeResume_AppendsToExistingProfile(t *testing.T) {
	updatedAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	repo := &fakeRepo{getRet: userprofile.Profile{
		UserID: 7, Specializations: []string{"frontend"}, Skills: []string{"go"},
		Seniorities: []string{"lead"}, ExcludedSkills: []string{"php"}, UpdatedAt: &updatedAt,
	}}
	res, err := userprofile.New(repo).MergeResume(context.Background(), 7,
		[]string{"backend", "frontend"}, []string{"go", "php", "docker"}, "junior")
	if err != nil {
		t.Fatalf("MergeResume: %v", err)
	}
	if repo.guardedUpsertCalls != 1 {
		t.Fatalf("guarded upsert calls = %d, want 1", repo.guardedUpsertCalls)
	}
	got := repo.guardedUpserted
	if s := strings.Join(got.Specializations, ","); s != "frontend,backend" {
		t.Errorf("Specializations = %q, want frontend,backend", s)
	}
	if s := strings.Join(got.Skills, ","); s != "go,docker" {
		t.Errorf("Skills = %q, want go,docker (php stays avoided)", s)
	}
	if s := strings.Join(got.Seniorities, ","); s != "lead" {
		t.Errorf("Seniorities = %q, want the user's lead untouched", s)
	}
	if res != (userprofile.ResumeMerge{AddedSkills: 1, AddedSpecializations: 1}) {
		t.Errorf("result = %+v", res)
	}
}

// Roles past the cap are counted, not stored, and a CV with nothing new writes nothing.
func TestMergeResume_CapsRolesAndSkipsNoopWrite(t *testing.T) {
	held := []string{"backend", "frontend", "fullstack", "mobile", "devops", "data_engineering", "data_science", "ml_ai", "qa", "security"}
	repo := &fakeRepo{getRet: userprofile.Profile{UserID: 7, Specializations: held, Skills: []string{"go"}}}
	res, err := userprofile.New(repo).MergeResume(context.Background(), 7, []string{"design", "backend"}, []string{"Go"}, "")
	if err != nil {
		t.Fatalf("MergeResume: %v", err)
	}
	if repo.upsertCalled || repo.guardedUpsertCalls != 0 {
		t.Error("wrote a profile the CV added nothing to")
	}
	if res.DroppedSpecializations != 1 || res.AddedSpecializations != 0 {
		t.Errorf("result = %+v, want one role dropped by the cap", res)
	}
}

// A Save landing between the read and the write wins; the merge re-reads and retries.
func TestMergeResume_RetriesOnConflict(t *testing.T) {
	updatedAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		getRet:            userprofile.Profile{UserID: 7, Skills: []string{"go"}, UpdatedAt: &updatedAt},
		guardedUpsertErrs: []error{userprofile.ErrConflict, nil},
	}
	if _, err := userprofile.New(repo).MergeResume(context.Background(), 7, nil, []string{"docker"}, ""); err != nil {
		t.Fatalf("MergeResume: %v", err)
	}
	if repo.guardedUpsertCalls != 2 {
		t.Errorf("guarded upsert calls = %d, want 2", repo.guardedUpsertCalls)
	}
}
