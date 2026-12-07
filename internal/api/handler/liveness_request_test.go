package handler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
)

type fakeRequester struct {
	ids []int64
	err error
}

func (f *fakeRequester) RequestLivenessProbe(_ context.Context, id int64) error {
	f.ids = append(f.ids, id)
	return f.err
}

func TestRequestLivenessProbeEligibility(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	seen := func(ago time.Duration) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: now.Add(-ago), Valid: true}
	}
	base := db.Job{ID: 7, Source: "linkedin", LastSeenAt: seen(72 * time.Hour)}
	cases := []struct {
		name string
		mut  func(*db.Job)
		want bool
	}{
		{"stale open linkedin", func(*db.Job) {}, true},
		{"closed", func(j *db.Job) { j.ClosedAt = seen(time.Hour) }, false},
		{"private", func(j *db.Job) { j.IsPrivate = true }, false},
		{"other source", func(j *db.Job) { j.Source = "greenhouse" }, false},
		{"seen recently", func(j *db.Job) { j.LastSeenAt = seen(47 * time.Hour) }, false},
		{"never seen", func(j *db.Job) { j.LastSeenAt = pgtype.Timestamptz{} }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			job := base
			tc.mut(&job)
			q := &fakeRequester{}
			done := requestLivenessProbe(q, job, now)
			if (done != nil) != tc.want {
				t.Fatalf("queued = %v, want %v", done != nil, tc.want)
			}
			if done != nil {
				<-done
				if len(q.ids) != 1 || q.ids[0] != 7 {
					t.Fatalf("ids = %v", q.ids)
				}
			} else if len(q.ids) != 0 {
				t.Fatalf("query issued for ineligible job: %v", q.ids)
			}
		})
	}
}

func TestRequestLivenessProbeSwallowsError(t *testing.T) {
	now := time.Now()
	job := db.Job{ID: 1, Source: "linkedin", LastSeenAt: pgtype.Timestamptz{Time: now.Add(-72 * time.Hour), Valid: true}}
	done := requestLivenessProbe(&fakeRequester{err: errors.New("pool timeout")}, job, now)
	<-done
}

type blockingRequester struct{ release chan struct{} }

func (b *blockingRequester) RequestLivenessProbe(context.Context, int64) error {
	<-b.release
	return nil
}

func TestRequestLivenessProbeDropsWhenGateFull(t *testing.T) {
	now := time.Now()
	job := db.Job{ID: 1, Source: "linkedin", LastSeenAt: pgtype.Timestamptz{Time: now.Add(-72 * time.Hour), Valid: true}}
	q := &blockingRequester{release: make(chan struct{})}
	var dones []<-chan struct{}
	for range cap(livenessRequestSlots) {
		d := requestLivenessProbe(q, job, now)
		if d == nil {
			t.Fatal("dropped before the gate was full")
		}
		dones = append(dones, d)
	}
	if d := requestLivenessProbe(q, job, now); d != nil {
		t.Fatal("request beyond the gate was not dropped")
	}
	close(q.release)
	for _, d := range dones {
		<-d
	}
	if d := requestLivenessProbe(&fakeRequester{}, job, now); d == nil {
		t.Fatal("gate not released")
	} else {
		<-d
	}
}
