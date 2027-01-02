package certifications

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
)

type fakeSource struct {
	name  string
	certs []Certification
	err   error
}

func (s fakeSource) Provider() string                               { return s.name }
func (s fakeSource) Fetch(context.Context) ([]Certification, error) { return s.certs, s.err }

type fakeStore struct {
	open      map[string]int64
	upsertErr error
	upserts   []db.UpsertCertificationParams
	adopted   []string
	closedFor []string
	toCount   []db.ListCertificationsToCountRow
	counts    map[int64]int64
}

func (f *fakeStore) UpsertCertification(_ context.Context, p db.UpsertCertificationParams) (db.UpsertCertificationRow, error) {
	f.upserts = append(f.upserts, p)
	return db.UpsertCertificationRow{ID: int64(len(f.upserts)), Inserted: true}, f.upsertErr
}

func (f *fakeStore) AdoptCertification(_ context.Context, p db.AdoptCertificationParams) error {
	f.adopted = append(f.adopted, p.Slug)
	return nil
}

func (f *fakeStore) CountOpenCertificationsBySource(_ context.Context, source string) (int64, error) {
	return f.open[source], nil
}

func (f *fakeStore) CloseUnseenCertifications(_ context.Context, p db.CloseUnseenCertificationsParams) (int64, error) {
	f.closedFor = append(f.closedFor, p.Source)
	return 0, nil
}

func (f *fakeStore) ListCertificationsToCount(context.Context) ([]db.ListCertificationsToCountRow, error) {
	return f.toCount, nil
}

func (f *fakeStore) SetCertificationJobCount(_ context.Context, p db.SetCertificationJobCountParams) error {
	if f.counts == nil {
		f.counts = map[int64]int64{}
	}
	f.counts[p.ID] = p.JobCount.Int64
	return nil
}

type fakeCounter map[string]int64

func (f fakeCounter) Count(_ context.Context, phrase string) (int64, error) {
	n, ok := f[phrase]
	if !ok {
		return 0, errors.New("search is down")
	}
	return n, nil
}

func certs(slugs ...string) []Certification {
	out := make([]Certification, len(slugs))
	for i, s := range slugs {
		out[i] = Certification{ExternalID: s, Slug: s, Name: s}
	}
	return out
}

func TestRunClosesOnlyAfterACompleteFetch(t *testing.T) {
	store := &fakeStore{open: map[string]int64{"broken": 3, "empty": 3, "cut": 5, "half": 4, "new": 0}}
	rep, err := Run(context.Background(), store, fakeCounter{}, []Source{
		fakeSource{name: "broken", err: errors.New("503")},
		fakeSource{name: "empty"},
		fakeSource{name: "cut", certs: certs("a", "b")},
		fakeSource{name: "half", certs: certs("c", "d")},
		fakeSource{name: "new", certs: certs("e")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"half", "new"}; !slices.Equal(store.closedFor, want) {
		t.Errorf("closed for %v, want %v", store.closedFor, want)
	}
	if want := []string{"broken", "empty", "cut"}; !slices.Equal(rep.Failed, want) {
		t.Errorf("failed %v, want %v", rep.Failed, want)
	}
	// What a truncated source did return is still written.
	if len(store.upserts) != 5 {
		t.Errorf("upserts = %d, want 5", len(store.upserts))
	}
}

func TestRunCountsRepeatsOnceAndJudgesTruncationOnWhatIsLeft(t *testing.T) {
	store := &fakeStore{open: map[string]int64{"dup": 4}}
	rep, err := Run(context.Background(), store, fakeCounter{}, []Source{
		fakeSource{name: "dup", certs: certs("a", "a", "a", "a")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.upserts) != 1 || len(store.closedFor) != 0 || len(rep.Failed) != 1 {
		t.Errorf("upserts=%d closedFor=%v failed=%v", len(store.upserts), store.closedFor, rep.Failed)
	}
}

func TestRunSetsTheSearchPhraseFromTheVerifiedList(t *testing.T) {
	store := &fakeStore{}
	if _, err := Run(context.Background(), store, fakeCounter{}, []Source{
		fakeSource{name: "s", certs: certs("cissp", "no-such-certification")},
	}); err != nil {
		t.Fatal(err)
	}
	if got := store.upserts[0].SearchPhrase; got != "CISSP" {
		t.Errorf("phrase of cissp = %q", got)
	}
	if got := store.upserts[1].SearchPhrase; got != "" {
		t.Errorf("phrase of an unlisted certification = %q, want none", got)
	}
	if store.upserts[0].Skills == nil {
		t.Error("skills must be an empty array, never null")
	}
}

func TestRunKeepsTheOldCountWhenSearchFails(t *testing.T) {
	store := &fakeStore{toCount: []db.ListCertificationsToCountRow{
		{ID: 1, Slug: "cissp", SearchPhrase: "CISSP"},
		{ID: 2, Slug: "cka", SearchPhrase: "CKA"},
	}}
	rep, err := Run(context.Background(), store, fakeCounter{"CKA": 7}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, wrote := store.counts[1]; wrote {
		t.Error("a failed count was written")
	}
	if store.counts[2] != 7 || rep.Counted != 1 || rep.CountFailed != 1 {
		t.Errorf("counts=%v report=%+v", store.counts, rep)
	}
}

// A source that could read only some of its programmes says so: what it read is written,
// and nothing of it is closed, however many it read.
func TestRunClosesNothingAfterAPartialFetch(t *testing.T) {
	store := &fakeStore{open: map[string]int64{"partial": 3}}
	rep, err := Run(context.Background(), store, fakeCounter{}, []Source{
		fakeSource{name: "partial", certs: certs("a", "b"), err: fmt.Errorf("1 unread: %w", ErrPartial)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.upserts) != 2 || len(store.closedFor) != 0 || !slices.Equal(rep.Failed, []string{"partial"}) {
		t.Errorf("upserts %d, closed %v, failed %v", len(store.upserts), store.closedFor, rep.Failed)
	}
}

// Two entries under one slug are one programme: the first is kept, so the table's unique
// slug never stops a run.
func TestRunKeepsOneEntryPerSlug(t *testing.T) {
	store := &fakeStore{open: map[string]int64{}}
	_, err := Run(context.Background(), store, fakeCounter{}, []Source{
		fakeSource{name: "s", certs: []Certification{{ExternalID: "1", Slug: "a"}, {ExternalID: "2", Slug: "a"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.upserts) != 1 || store.upserts[0].ExternalID != "1" {
		t.Errorf("upserts %+v", store.upserts)
	}
}
