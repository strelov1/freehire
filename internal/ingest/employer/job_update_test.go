package employer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/ingest/moderation"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
)

func TestUpdateVacancy_MergesThePatchOntoTheCurrentContent(t *testing.T) {
	jobs := newFakeJobRepo()
	s := activeService(t, 1, jobs, &fakeMinter{})
	j, err := job.New(job.Draft{Input: jobderive.Input{
		Source: jobSource, ExternalID: "https://acme.test/jobs/1", Title: "Go Engineer", Company: "Acme", Location: "Remote",
	}})
	if err != nil {
		t.Fatalf("seed job.New: %v", err)
	}
	slug := j.Fields().PublicSlug
	jobs.seed(slug, 1, j.Fields())

	newTitle := "Senior Go Engineer"
	_, _, err = s.UpdateVacancy(context.Background(), 1, slug, VacancyPatch{Title: &newTitle})
	if err != nil {
		t.Fatalf("UpdateVacancy: %v", err)
	}
	if jobs.bySlug[slug].Title != newTitle {
		t.Errorf("Title = %q, want %q", jobs.bySlug[slug].Title, newTitle)
	}
	if jobs.bySlug[slug].Location != "Remote" {
		t.Errorf("Location = %q, want the unchanged original (nil in the patch)", jobs.bySlug[slug].Location)
	}
}

func TestUpdateVacancy_RefusesALocationOverTheLimit(t *testing.T) {
	jobs := newFakeJobRepo()
	s := activeService(t, 1, jobs, &fakeMinter{})
	j, err := job.New(job.Draft{Input: jobderive.Input{
		Source: jobSource, ExternalID: "https://acme.test/jobs/1", Title: "Go Engineer", Company: "Acme", Location: "Remote",
	}})
	if err != nil {
		t.Fatalf("seed job.New: %v", err)
	}
	slug := j.Fields().PublicSlug
	jobs.seed(slug, 1, j.Fields())

	longest := strings.Repeat("ü", moderation.MaxLocation)
	if _, _, err := s.UpdateVacancy(context.Background(), 1, slug, VacancyPatch{Location: &longest}); err != nil {
		t.Errorf("a location of exactly the limit was refused: %v", err)
	}
	tooLong := longest + "ü"
	if _, _, err := s.UpdateVacancy(context.Background(), 1, slug, VacancyPatch{Location: &tooLong}); !errors.Is(err, moderation.ErrInvalid) {
		t.Errorf("err = %v, want moderation.ErrInvalid for a location over the limit", err)
	}
}

func TestUpdateVacancy_RefusesAnotherEmployersVacancy(t *testing.T) {
	jobs := newFakeJobRepo()
	s := activeService(t, 1, jobs, &fakeMinter{})
	activate(t, s, 2, "Bravo") // employer B, no vacancy of its own here

	j, err := job.New(job.Draft{Input: jobderive.Input{
		Source: jobSource, ExternalID: "https://acme.test/jobs/1", Title: "Go Engineer", Company: "Acme",
	}})
	if err != nil {
		t.Fatalf("seed job.New: %v", err)
	}
	jobs.seed(j.Fields().PublicSlug, 1, j.Fields()) // owned by employer A (userID 1)

	newTitle := "Hijacked"
	if _, _, err := s.UpdateVacancy(context.Background(), 2, j.Fields().PublicSlug, VacancyPatch{Title: &newTitle}); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("err = %v, want ErrJobNotFound: userID 2 editing userID 1's vacancy", err)
	}
}

func TestUpdateVacancy_ReplacesTheQuestionsOfAnOnSiteVacancy(t *testing.T) {
	jobs := newFakeJobRepo()
	s := activeService(t, 1, jobs, &fakeMinter{repo: jobs})
	f := onSiteFields(t, job.DirectApplyPrefix+"a")
	jobs.seed("go-engineer", 1, f)

	other := applyform.EmployerQuestion{Label: "Notice period?", Type: applyform.TypeText}
	qs := []applyform.EmployerQuestion{other}
	if _, _, err := s.UpdateVacancy(context.Background(), 1, "go-engineer", VacancyPatch{Questions: &qs}); err != nil {
		t.Fatalf("UpdateVacancy: %v", err)
	}
	if got := jobs.forms[f.ExternalID]; len(got.Fields) != 1 || got.Fields[0].Label != "Notice period?" {
		t.Errorf("stored form = %+v", got)
	}
}

func TestUpdateVacancy_RefusesQuestionsOrAModeChange(t *testing.T) {
	external := ApplyExternal
	freehire := ApplyFreehire
	qs := []applyform.EmployerQuestion{permitQuestion}
	bad := []applyform.EmployerQuestion{{Label: "Q", Type: applyform.TypeSelect, Options: []string{"A"}}}
	cases := map[string]struct {
		externalID string
		patch      VacancyPatch
	}{
		"on-site to external":          {job.DirectApplyPrefix + "a", VacancyPatch{ApplyMode: &external}},
		"external to on-site":          {"https://acme.test/jobs/1", VacancyPatch{ApplyMode: &freehire}},
		"questions on an external one": {"https://acme.test/jobs/1", VacancyPatch{Questions: &qs}},
		"malformed questions":          {job.DirectApplyPrefix + "a", VacancyPatch{Questions: &bad}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			jobs := newFakeJobRepo()
			s := activeService(t, 1, jobs, &fakeMinter{repo: jobs})
			jobs.seed("go-engineer", 1, onSiteFields(t, tc.externalID))
			if _, _, err := s.UpdateVacancy(context.Background(), 1, "go-engineer", tc.patch); !errors.Is(err, ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalid", err)
			}
			if len(jobs.forms) != 0 {
				t.Error("a refused edit must not store a form")
			}
		})
	}
}

func TestUpdateVacancy_SameModeIsNotAChange(t *testing.T) {
	jobs := newFakeJobRepo()
	s := activeService(t, 1, jobs, &fakeMinter{repo: jobs})
	jobs.seed("go-engineer", 1, onSiteFields(t, job.DirectApplyPrefix+"a"))
	freehire := ApplyFreehire
	if _, _, err := s.UpdateVacancy(context.Background(), 1, "go-engineer", VacancyPatch{ApplyMode: &freehire}); err != nil {
		t.Errorf("restating the current mode: %v", err)
	}
}
