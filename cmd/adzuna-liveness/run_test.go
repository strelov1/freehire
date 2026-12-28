package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/externalid"
)

// fakeStore hands out n adzuna candidates and records what a pass wrote.
type fakeStore struct {
	n       int
	strikes int32
	closed  []db.MarkLivenessExpiredParams
	reset   []int64
}

func (f *fakeStore) SelectScraplingLivenessCandidates(context.Context, db.SelectScraplingLivenessCandidatesParams) ([]db.SelectScraplingLivenessCandidatesRow, error) {
	rows := make([]db.SelectScraplingLivenessCandidatesRow, f.n)
	for i := range rows {
		rows[i] = db.SelectScraplingLivenessCandidatesRow{
			ID: int64(i + 1), ExternalID: fmt.Sprintf("it-jobs:%d", i+1), LivenessStrikes: f.strikes,
			URL: fmt.Sprintf("https://www.adzuna.de/details/%d?utm_medium=api", i+1),
		}
	}
	return rows, nil
}

func (f *fakeStore) MarkLivenessExpired(_ context.Context, arg db.MarkLivenessExpiredParams) (db.MarkLivenessExpiredRow, error) {
	f.closed = append(f.closed, arg)
	return db.MarkLivenessExpiredRow{ClosedAt: pgtype.Timestamptz{Valid: true}}, nil
}

func (f *fakeStore) ResetLivenessStrikes(_ context.Context, id int64) error {
	f.reset = append(f.reset, id)
	return nil
}

// unpaced is the adzuna route without its wait between probes.
func unpaced() route {
	r := adzuna
	r.interval = 0
	return r
}

func TestRunWritesOnlyWhatThePostingsOwnPageSays(t *testing.T) {
	st := &fakeStore{n: 3, strikes: 1}
	failed := unpaced().run(t.Context(), st, func(_ context.Context, pageURL string) (int, string, error) {
		switch {
		case strings.Contains(pageURL, "/details/1?"):
			return 410, "", nil
		case strings.Contains(pageURL, "/details/2?"):
			return 200, `{"@type":"JobPosting"}`, nil
		default:
			return 403, "", nil
		}
	}, 100)
	if failed != 0 {
		t.Errorf("run() = %d failures, want 0", failed)
	}
	if len(st.closed) != 1 || st.closed[0].ID != 1 || st.closed[0].Threshold != closeThreshold {
		t.Errorf("closed = %+v, want posting 1 at threshold %d", st.closed, closeThreshold)
	}
	if len(st.reset) != 1 || st.reset[0] != 2 {
		t.Errorf("reset strikes of %v, want posting 2", st.reset)
	}
}

// Twelve hours a day the whole sample used to go unanswered and the run still reported success.
func TestRunStopsAndFailsWhenTheSourceAnswersNothing(t *testing.T) {
	st := &fakeStore{n: 200}
	asked := 0
	failed := unpaced().run(t.Context(), st, func(context.Context, string) (int, string, error) {
		asked++
		return 403, "", nil
	}, 200)
	if asked != maxSilent {
		t.Errorf("asked %d times, want to stop after %d unanswered in a row", asked, maxSilent)
	}
	if failed == 0 {
		t.Error("run() reported success although the source answered nothing")
	}
}

// A sample too small to reach maxSilent is still a source that answered nothing.
func TestRunFailsOnASmallSampleLeftUnanswered(t *testing.T) {
	refuse := func(context.Context, string) (int, string, error) { return 403, "", nil }
	for n, want := range map[int]int{0: 0, 1: 1, maxSilent - 1: 1, maxSilent: 1} {
		if failed := unpaced().run(t.Context(), &fakeStore{n: n}, refuse, 200); failed != want {
			t.Errorf("run() over %d refused probes = %d failures, want %d", n, failed, want)
		}
	}
}

// A row whose stored url cannot be read is not a probe, and must not hide that no probe was answered.
func TestRunFailsWhenNothingWasAnsweredBesideUnreadableRows(t *testing.T) {
	refuse := func(context.Context, string) (int, string, error) { return 403, "", nil }
	for _, unreadable := range []int{1, 3} {
		r := unpaced()
		read := r.pageURL
		r.pageURL = func(externalID, url string) (string, bool) {
			if id, _ := externalid.NumericID(externalID); id <= strconv.Itoa(unreadable) {
				return "", false
			}
			return read(externalID, url)
		}
		if failed := r.run(t.Context(), &fakeStore{n: 3}, refuse, 200); failed != 1 {
			t.Errorf("run() with %d of 3 rows unreadable and the rest refused = %d failures, want 1", unreadable, failed)
		}
	}
}

func TestRunGoesOnWhileTheSourceStillAnswers(t *testing.T) {
	st := &fakeStore{n: 200}
	asked := 0
	failed := unpaced().run(t.Context(), st, func(context.Context, string) (int, string, error) {
		asked++
		if asked%(maxSilent-1) == 0 {
			return 200, "JobPosting", nil
		}
		return 429, "", nil
	}, 200)
	if asked != 200 || failed != 0 {
		t.Errorf("asked %d times with %d failures, want all 200 and none", asked, failed)
	}
}

func TestRepairRefusesAnUnboundedOrUnknownRepair(t *testing.T) {
	for _, r := range []repair{
		{reason: "moderated", fromID: 1},
		{reason: "unseen"},
	} {
		if r.check() == nil {
			t.Errorf("check() accepted %+v", r)
		}
	}
	if err := (repair{reason: "probe_expired", fromID: 1}).check(); err != nil {
		t.Errorf("check() = %v, want accepted", err)
	}
}
