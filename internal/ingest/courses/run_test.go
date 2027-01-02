package courses

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

type fakeSource struct {
	name string
	list []Course
	err  error
}

func (s fakeSource) Provider() string                        { return s.name }
func (s fakeSource) Fetch(context.Context) ([]Course, error) { return s.list, s.err }

type fakeStore struct {
	open      int64
	upserts   []db.UpsertCourseParams
	closedFor []string
	cutoff    time.Time
	reject    string // "source/external id" of the row the database refuses
}

func (f *fakeStore) UpsertCourse(_ context.Context, p db.UpsertCourseParams) (bool, error) {
	if p.Source+"/"+p.ExternalID == f.reject {
		return false, errors.New("invalid byte sequence")
	}
	f.upserts = append(f.upserts, p)
	return true, nil
}

func (f *fakeStore) CountOpenCourses(context.Context, string) (int64, error) { return f.open, nil }

func (f *fakeStore) CloseUnseenCourses(_ context.Context, p db.CloseUnseenCoursesParams) (int64, error) {
	f.closedFor = append(f.closedFor, p.Source)
	f.cutoff = p.SeenBefore.Time
	return 0, nil
}

func list(n int) []Course {
	out := make([]Course, n)
	for i := range out {
		out[i] = Course{ExternalID: strconv.Itoa(i), Title: "Course " + strconv.Itoa(i), URL: "https://example.com"}
	}
	return out
}

func run(t *testing.T, store *fakeStore, sources ...Source) Report {
	t.Helper()
	rep, err := Run(context.Background(), store, sources)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestRunWritesAndSweepsAWholeAnswer(t *testing.T) {
	store := &fakeStore{open: 4}
	rep := run(t, store, fakeSource{name: "ok", list: append(list(2), list(1)...)})
	if len(rep.Failed) != 0 || len(store.upserts) != 2 {
		t.Fatalf("failed %v, upserts %d (a repeat is written once)", rep.Failed, len(store.upserts))
	}
	if !slices.Equal(store.closedFor, []string{"ok"}) {
		t.Errorf("sweep: %v", store.closedFor)
	}
	if age := time.Since(store.cutoff); age < unseenGrace || age > unseenGrace+time.Minute {
		t.Errorf("grace: %v", age)
	}
	if p := store.upserts[0]; p.Source != "ok" || p.Skills == nil || p.Certifications == nil || p.DurationHours.Valid || p.IsFree.Valid {
		t.Errorf("params: %+v", p)
	}
}

func TestRunNeverClosesOnABadAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		open    int64
		src     fakeSource
		written int
	}{
		"error":                  {open: 10, src: fakeSource{err: errors.New("503")}},
		"empty":                  {open: 10, src: fakeSource{}},
		"empty on a first run":   {open: 0, src: fakeSource{}},
		"under half of the open": {open: 10, src: fakeSource{list: list(4)}, written: 4},
	} {
		tc.src.name = "bad"
		store := &fakeStore{open: tc.open}
		rep := run(t, store, tc.src, fakeSource{name: "good", list: list(5)})
		if !slices.Equal(rep.Failed, []string{"bad"}) {
			t.Errorf("%s: failed = %v", name, rep.Failed)
		}
		if !slices.Equal(store.closedFor, []string{"good"}) {
			t.Errorf("%s: sweep ran for %v", name, store.closedFor)
		}
		if len(store.upserts) != tc.written+5 {
			t.Errorf("%s: %d upserts", name, len(store.upserts))
		}
	}
}

// One refused row costs only itself: the rest of the source is written, and the source is
// reported failed with no sweep, since a row it still lists was not re-seen.
func TestRunSkipsAndCountsARefusedRow(t *testing.T) {
	store := &fakeStore{reject: "bad/1"}
	rep := run(t, store, fakeSource{name: "bad", list: list(3)}, fakeSource{name: "good", list: list(2)})
	if !slices.Equal(rep.Failed, []string{"bad"}) || !slices.Equal(store.closedFor, []string{"good"}) {
		t.Errorf("failed %v, swept %v", rep.Failed, store.closedFor)
	}
	if len(store.upserts) != 4 || rep.Rejected != 1 || rep.Inserted != 4 {
		t.Errorf("upserts %d, report %+v", len(store.upserts), rep)
	}
}

func TestRunStripsNULFromEveryTextField(t *testing.T) {
	store := &fakeStore{}
	run(t, store, fakeSource{name: "ok", list: []Course{{
		ExternalID: "a\x00b", Title: "T", Organization: "O", URL: "https://e.test/\x00x",
		ImageURL: "https://e.test/\x00i.png", Summary: "s\x00um\xff", Level: "", Language: "en",
		Skills: []string{"go\x00"}, Certifications: []string{"c\x00ka"},
	}}})
	if len(store.upserts) != 1 {
		t.Fatalf("upserts: %d", len(store.upserts))
	}
	p := store.upserts[0]
	got := []string{p.ExternalID, p.URL, p.ImageUrl, p.Summary, p.Skills[0], p.Certifications[0]}
	want := []string{"ab", "https://e.test/x", "https://e.test/i.png", "sum", "go", "cka"}
	if !slices.Equal(got, want) {
		t.Errorf("params: %q", got)
	}
}

func TestRunCleansWhatItStores(t *testing.T) {
	store := &fakeStore{}
	run(t, store, fakeSource{name: "ok", list: []Course{
		{ExternalID: "1", Title: "  Go\x00  basics ", Organization: " MIT ", URL: "https://e.test/1", ImageURL: "http://e.test/i.png"},
		{ExternalID: "2", Title: "Script", URL: "javascript:alert(1)"},
	}})
	if len(store.upserts) != 1 {
		t.Fatalf("upserts: %d (a link that is not https is not stored)", len(store.upserts))
	}
	if p := store.upserts[0]; p.Title != "Go basics" || p.Provider != "MIT" || p.ImageUrl != "" {
		t.Errorf("params: %q %q %q", p.Title, p.Provider, p.ImageUrl)
	}
}

// A run cut off mid-write reports only what was written: the rest was neither written nor
// refused.
type cancelling struct {
	*fakeStore
	cancel context.CancelFunc
}

func (c cancelling) UpsertCourse(context.Context, db.UpsertCourseParams) (bool, error) {
	c.cancel()
	return false, context.Canceled
}

func TestRunCountsOnlyWhatItWroteWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rep, err := Run(ctx, cancelling{&fakeStore{}, cancel}, []Source{fakeSource{name: "ok", list: list(10)}})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Seen != 0 || rep.Rejected != 1 {
		t.Errorf("report %+v", rep)
	}
}
