package events

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

type fakeSource struct {
	name string
	evs  []Event
	err  error
}

func (s fakeSource) Provider() string                       { return s.name }
func (fakeSource) Rank() int16                              { return 10 }
func (s fakeSource) Fetch(context.Context) ([]Event, error) { return s.evs, s.err }

type fakeStore struct {
	upserts     []db.UpsertEventParams
	closedFor   []string
	endedClosed bool
	linked      bool
}

func (f *fakeStore) UpsertEvent(_ context.Context, p db.UpsertEventParams) (db.UpsertEventRow, error) {
	f.upserts = append(f.upserts, p)
	return db.UpsertEventRow{ID: int64(len(f.upserts)), Inserted: true}, nil
}

func (f *fakeStore) CloseUnseenEvents(_ context.Context, p db.CloseUnseenEventsParams) (int64, error) {
	f.closedFor = append(f.closedFor, p.Source)
	return 0, nil
}

func (f *fakeStore) CloseEndedEvents(context.Context) (int64, error) {
	f.endedClosed = true
	return 0, nil
}

func (f *fakeStore) LinkDuplicateEvents(context.Context) (int64, error) {
	f.linked = true
	return 0, nil
}

func TestRunSkipsAFailedSourceWithoutClosingIt(t *testing.T) {
	future := time.Now().Add(48 * time.Hour)
	past := time.Now().Add(-72 * time.Hour)
	store := &fakeStore{}
	rep, err := Run(context.Background(), store, []Source{
		fakeSource{name: "broken", err: errors.New("503")},
		fakeSource{name: "ok", evs: []Event{
			{ExternalID: "1", Title: "A", Kind: KindHackathon, Format: FormatOnline, StartsAt: future},
			{ExternalID: "1", Title: "A again", Kind: KindHackathon, Format: FormatOnline, StartsAt: future},
			{ExternalID: "2", Title: "Over", Kind: KindHackathon, Format: FormatOnline, StartsAt: past, EndsAt: &past},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Failed) != 1 || rep.Failed[0] != "broken" {
		t.Errorf("failed: %v", rep.Failed)
	}
	if len(store.closedFor) != 1 || store.closedFor[0] != "ok" {
		t.Errorf("unseen close ran for %v; a failed source must keep its listing", store.closedFor)
	}
	if len(store.upserts) != 1 || store.upserts[0].ExternalID != "1" {
		t.Errorf("upserts: %+v (repeat and ended events must be skipped)", store.upserts)
	}
	if p := store.upserts[0]; p.Themes == nil || p.SourceRank != 10 || p.NormTitle != "a" || p.EndsAt.Valid {
		t.Errorf("params: %+v", p)
	}
	if !store.endedClosed || !store.linked {
		t.Error("the date close and the duplicate fold must run")
	}
}

func TestRunKeepsTheListingOfASourceThatReturnsNothing(t *testing.T) {
	store := &fakeStore{}
	rep, err := Run(context.Background(), store, []Source{fakeSource{name: "reshaped"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rep.Failed, []string{"reshaped"}) {
		t.Errorf("failed = %v, want the empty source", rep.Failed)
	}
	if len(store.closedFor) != 0 {
		t.Errorf("unseen close ran for %v; an empty answer must keep the listing", store.closedFor)
	}
}

func TestRunWritesARepeatedThemeOnce(t *testing.T) {
	store := &fakeStore{}
	_, err := Run(context.Background(), store, []Source{
		fakeSource{name: "ok", evs: []Event{{
			ExternalID: "1", Title: "A", Kind: KindConference, Format: FormatOnline,
			StartsAt: time.Now().Add(48 * time.Hour), Themes: []string{"web", "ai", "web", "developer", "ai"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := store.upserts[0].Themes, []string{"web", "ai", "developer"}; !slices.Equal(got, want) {
		t.Errorf("themes = %v, want %v", got, want)
	}
}
