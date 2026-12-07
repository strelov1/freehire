package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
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

// viewedApp mounts the jobs routes through the contract with store behind the beacon, so a
// request crosses markHumanClient -> fasthttp user value -> adaptor -> MarkJobViewed.
func viewedApp(store *fakeGoStore) *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	mountJobsContract(app, &jobsHandlers{views: store}, middleware{})
	return app
}

func postViewed(t *testing.T, app *fiber.App, slug string, ua string, headers ...string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/jobs/"+slug+"/viewed", nil)
	// Set even when empty, so an empty case never falls back to a client's default user agent.
	req.Header["User-Agent"] = []string{ua}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func staleLinkedIn(id int64, slug string) db.Job {
	return db.Job{ID: id, Source: "linkedin", ExternalID: slug, PublicSlug: slug,
		URL:        "https://www.linkedin.com/jobs/view/" + slug + "/",
		LastSeenAt: pgtype.Timestamptz{Time: time.Now().Add(-72 * time.Hour), Valid: true}}
}

func TestViewedBeaconFromABrowserQueuesAStaleLinkedInPosting(t *testing.T) {
	j := staleLinkedIn(7, "4495797161")
	store := &fakeGoStore{probes: make(chan int64, 4), jobs: map[string]db.Job{j.PublicSlug: j}}
	if code := postViewed(t, viewedApp(store), j.PublicSlug, browserUA); code != fiber.StatusNoContent {
		t.Fatalf("status = %d, want 204", code)
	}
	select {
	case id := <-store.probes:
		if id != j.ID {
			t.Fatalf("queued job %d, want %d", id, j.ID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the beacon queued no probe for a stale open LinkedIn posting")
	}
}

// Every other case answers the same 204 and writes nothing: the beacon never fails the page and
// tells nothing about a job.
func TestViewedBeaconAnswers204AndQueuesNothingOtherwise(t *testing.T) {
	j := staleLinkedIn(7, "4495797161")
	private := staleLinkedIn(8, "4495797162")
	private.IsPrivate = true
	fresh := staleLinkedIn(9, "4495797163")
	fresh.LastSeenAt.Time = time.Now()
	jobs := map[string]db.Job{j.PublicSlug: j, private.PublicSlug: private, fresh.PublicSlug: fresh}

	cases := []struct {
		name, slug, ua string
		lookupErr      error
		headers        []string
	}{
		{"cross-site browser", j.PublicSlug, browserUA, nil, []string{"Sec-Fetch-Site", "cross-site"}},
		{"googlebot", j.PublicSlug, "Mozilla/5.0 (compatible; Googlebot/2.1)", nil, nil},
		{"empty user agent", j.PublicSlug, "", nil, nil},
		{"unknown slug", "never-existed", browserUA, nil, nil},
		{"private posting", private.PublicSlug, browserUA, nil, nil},
		{"recently seen posting", fresh.PublicSlug, browserUA, nil, nil},
		{"lookup failure", j.PublicSlug, browserUA, errors.New("pool timeout"), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeGoStore{probes: make(chan int64, 4), jobs: jobs, lookupErr: tc.lookupErr}
			if code := postViewed(t, viewedApp(store), tc.slug, tc.ua, tc.headers...); code != fiber.StatusNoContent {
				t.Fatalf("status = %d, want 204", code)
			}
			select {
			case id := <-store.probes:
				t.Fatalf("queued job %d", id)
			case <-time.After(100 * time.Millisecond):
			}
		})
	}
}

// Without markHumanClient in front, the caller is taken for a bot: a route wired by mistake
// queues nothing rather than everything.
func TestMarkJobViewedWithoutTheClientFlagQueuesNothing(t *testing.T) {
	j := staleLinkedIn(7, "4495797161")
	store := &fakeGoStore{jobs: map[string]db.Job{j.PublicSlug: j}}
	if done := markJobViewed(t.Context(), store, j.PublicSlug, time.Now()); done != nil {
		t.Fatal("queued a probe without the human-client flag")
	}
	human := context.WithValue(t.Context(), humanClientKey{}, true)
	done := markJobViewed(human, store, j.PublicSlug, time.Now())
	if done == nil {
		t.Fatal("a flagged person's view queued nothing")
	}
	<-done
}
