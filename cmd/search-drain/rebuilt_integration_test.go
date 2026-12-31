//go:build integration

package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
)

// serving is a live index that applied the log through seq.
func serving(seq int64) search.JobsPosition {
	return search.JobsPosition{Instance: "live", Source: "origin", Seq: seq}
}

// rebuiltAt is what reindex leaves: a loaded index at the position its scan began.
func rebuiltAt(seq int64) *fakeIndex {
	return &fakeIndex{position: search.JobsPosition{Instance: "candidate", Source: "origin", Seq: seq, Guarded: true}}
}

// behind seeds a log of four IDs and a rebuilt index that has the first of them:
// after it a job was edited, one closed and one physically removed. One more job
// waits in the queue.
type behind struct {
	edited, closed, gone, waiting int64
}

func seedBehind(t *testing.T, pool *pgxpool.Pool, engine *fakeSearchDB) behind {
	t.Helper()
	old := liveJob(t, pool, "old")
	b := behind{edited: liveJob(t, pool, "edited"), closed: liveJob(t, pool, "closed"), gone: 999999,
		waiting: liveJob(t, pool, "waiting")}
	testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", b.closed)
	acknowledged(t, pool, old, b.edited, b.closed, b.gone)
	testdb.Exec(t, pool, "DELETE FROM search_outbox")
	testdb.Exec(t, pool, "DELETE FROM search_delete_outbox")
	enqueue(t, pool, b.waiting)
	engine.rebuilt = rebuiltAt(1)
	engine.audit = inSync(t, pool)
	return b
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &logs
}

func TestRebuiltIndexCatchesUpAndIsPublished(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	b := seedBehind(t, pool, engine)
	rebuilt := engine.rebuilt
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 0 {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	if !slices.Equal(rebuilt.indexed, []int64{b.edited}) || !slices.Equal(rebuilt.closed, []int64{b.closed}) ||
		!slices.Equal(rebuilt.removed, []int64{b.gone}) {
		t.Fatalf("rebuilt index got %+v", rebuilt)
	}
	if last := rebuilt.saves[len(rebuilt.saves)-1]; last.Ready || last.Seq != 4 ||
		!slices.Equal(engine.published, []search.JobsPosition{rebuilt.position}) {
		t.Fatalf("saves %+v published %+v", rebuilt.saves, engine.published)
	}
	// The rest of the run is about the published index, which now holds the queue.
	if engine.position.Instance != "candidate" || engine.position.Seq != 5 || !slices.Equal(engine.indexed, []int64{b.waiting}) ||
		slices.Index(engine.calls, "publish") > slices.Index(engine.calls, "read") {
		t.Fatalf("live %+v calls %v", engine.fakeIndex, engine.calls)
	}
	if u, d := queueSizes(t, pool); u+d != 0 {
		t.Fatalf("queues %d/%d", u, d)
	}
	if want := "rebuild published: position=4 replay_ids=3 rejected_ids=0"; !strings.Contains(logs.String(), want) {
		t.Fatalf("log:\n%s", logs)
	}
}

func TestRebuiltIndexWithNothingToReplayIsPublishedAtOnce(t *testing.T) {
	pool := testdb.Pool(t)
	acknowledged(t, pool, liveJob(t, pool, "a"))
	engine := newFakeSearchDB(t, serving(1))
	engine.rebuilt = rebuiltAt(1)
	// An earlier run lost its publication and went on with the live index.
	engine.saves = make([]search.JobsCheckpoint, 1)
	openRecovery(t, pool, engine)
	if want := []string{"rebuilt read", "rebuilt save", "publish", "read"}; !slices.Equal(engine.calls[:4], want) || len(engine.published) != 1 {
		t.Fatalf("calls %v published %v", engine.calls, engine.published)
	}
}

func TestRebuiltIndexStillLoadingIsLeftAlone(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	b := seedBehind(t, pool, engine)
	engine.rebuilt = &fakeIndex{position: search.JobsPosition{Instance: "candidate", Guarded: true}}
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 0 {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	if engine.rebuilt == nil || len(engine.rebuilt.saves)+len(engine.rebuilt.indexed)+len(engine.published) != 0 ||
		!slices.Equal(engine.indexed, []int64{b.waiting}) || strings.Contains(logs.String(), "rebuild") {
		t.Fatalf("calls %v\n%s", engine.calls, logs)
	}
}

func TestMissingRebuiltIndexCostsOneRequest(t *testing.T) {
	pool := testdb.Pool(t)
	acknowledged(t, pool, liveJob(t, pool, "a"))
	engine := newFakeSearchDB(t, loaded(1))
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 0 {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	if engine.calls[0] != "rebuilt read" || slices.ContainsFunc(engine.calls[1:], func(call string) bool {
		return call == "publish" || strings.HasPrefix(call, "rebuilt ")
	}) || strings.Contains(logs.String(), "rebuild") {
		t.Fatalf("calls %v\n%s", engine.calls, logs)
	}
}

func TestRebuiltIndexRefusedPublishIsRetried(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	b := seedBehind(t, pool, engine)
	rebuilt := engine.rebuilt
	refused := true
	engine.refuse = func(call string, _ []int64) int {
		if call == "publish" && refused {
			return http.StatusServiceUnavailable
		}
		return 0
	}
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 1 {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	if len(engine.published) != 0 || engine.position.Instance != "live" || engine.position.Seq != 5 ||
		!slices.Equal(engine.indexed, []int64{b.waiting}) {
		t.Fatalf("live %+v", engine.fakeIndex)
	}
	if u, d := queueSizes(t, pool); u+d != 0 {
		t.Fatalf("queues %d/%d", u, d)
	}
	if !strings.Contains(logs.String(), "rebuild not published") || !strings.Contains(logs.String(), "DELETE /indexes/jobs_rebuild") {
		t.Fatalf("log:\n%s", logs)
	}

	// Only what the first run acknowledged itself is left to replay.
	refused, rebuilt.indexed, rebuilt.closed, rebuilt.removed = false, nil, nil, nil
	if code := runDrain(t, pool, engine); code != 0 {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	if !slices.Equal(rebuilt.indexed, []int64{b.waiting}) || len(rebuilt.closed)+len(rebuilt.removed) != 0 ||
		len(engine.published) != 1 || engine.published[0].Seq != 5 {
		t.Fatalf("rebuilt %+v published %+v", rebuilt, engine.published)
	}
}

func TestRebuiltIndexPublishedWithoutAReply(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	b := seedBehind(t, pool, engine)
	engine.lose = "publish"
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 0 || !strings.Contains(logs.String(), "rebuild published: position=4") {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	if engine.position.Instance != "candidate" || !slices.Equal(engine.indexed, []int64{b.waiting}) {
		t.Fatalf("live %+v", engine.fakeIndex)
	}
}

// A run that was killed or could not commit leaves changes in the live index
// that the log does not have, under a lease that may outlast this run.
func TestRebuiltIndexGetsWhatWasNeverAcknowledged(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	b := seedBehind(t, pool, engine)
	rebuilt := engine.rebuilt
	leased, retried, private := liveJob(t, pool, "leased"), liveJob(t, pool, "retried"), liveJob(t, pool, "private")
	testdb.Exec(t, pool, "UPDATE jobs SET is_private=true WHERE id=$1", private)
	testdb.Exec(t, pool, "DELETE FROM search_outbox WHERE job_id=ANY($1)", []int64{leased, retried, private})
	testdb.Exec(t, pool, "INSERT INTO search_outbox(job_id, job_posted_at, claimed_at) VALUES ($1, now(), now())", leased)
	testdb.Exec(t, pool, "INSERT INTO search_outbox(job_id, job_posted_at, attempts) VALUES ($1, now(), 1)", retried)
	testdb.Exec(t, pool, "INSERT INTO search_delete_outbox(job_id, claimed_at) VALUES ($1, now())", private)
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 0 {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	slices.Sort(rebuilt.indexed)
	slices.Sort(rebuilt.removed)
	if !slices.Equal(rebuilt.indexed, []int64{b.edited, leased, retried}) || !slices.Equal(rebuilt.removed, []int64{private, b.gone}) {
		t.Fatalf("rebuilt index got %+v", rebuilt)
	}
	if save := slices.Index(engine.calls, "publish") - 1; engine.calls[save] != "rebuilt save" ||
		!slices.Contains([]string{"rebuilt index", "rebuilt delete"}, engine.calls[save-1]) ||
		!strings.Contains(logs.String(), "replay_ids=6 rejected_ids=0") {
		t.Fatalf("calls %v\n%s", engine.calls, logs)
	}
	// Both leases still hold, so this run could not have done it later.
	if !queued(t, pool, "search_outbox", leased) || !queued(t, pool, "search_delete_outbox", private) {
		t.Fatal("a lease was taken over")
	}
}

func TestRebuiltIndexLeavesARejectedDocumentToTheQueue(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	b := seedBehind(t, pool, engine)
	rebuilt := engine.rebuilt
	dead := liveJob(t, pool, "dead")
	testdb.Exec(t, pool, "INSERT INTO search_outbox(job_id, job_posted_at, attempts, failed_at) VALUES ($1, now(), 5, now())", dead)
	engine.refuse = func(call string, ids []int64) int {
		if call == "rebuilt index" && (slices.Contains(ids, b.edited) || slices.Contains(ids, dead)) {
			return http.StatusBadRequest
		}
		return 0
	}
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 0 || !strings.Contains(logs.String(), "replay_ids=4 rejected_ids=2") {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	slices.Sort(engine.indexed)
	if len(rebuilt.indexed) != 0 || !slices.Equal(engine.indexed, []int64{b.edited, b.waiting}) {
		t.Fatalf("rebuilt %v live %v", rebuilt.indexed, engine.indexed)
	}
	if testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE job_id=$1 AND attempts=5 AND failed_at IS NOT NULL", dead) != 1 {
		t.Fatal("a dead letter got new attempts")
	}
}

// Its writes are refused then, which says nothing about the documents.
func TestRebuiltIndexDeletedDuringCatchUp(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	b := seedBehind(t, pool, engine)
	engine.refuse = func(call string, _ []int64) int {
		if call == "rebuilt index" {
			engine.rebuilt = nil
			return http.StatusBadRequest
		}
		return 0
	}
	logs := captureLog(t)
	if code := runDrain(t, pool, engine); code != 1 || !strings.Contains(logs.String(), "the index is gone") {
		t.Fatalf("exit %d\n%s", code, logs)
	}
	if !slices.Equal(engine.indexed, []int64{b.waiting}) || engine.position.Instance != "live" {
		t.Fatalf("live %+v", engine.fakeIndex)
	}
}

// A live index that cannot even say where it stands is what publishing mends.
func TestRebuiltIndexReplacesAnUnreadableLiveOne(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, serving(4))
	seedBehind(t, pool, engine)
	engine.refuse = func(call string, _ []int64) int {
		if call == "read" && len(engine.published) == 0 {
			return http.StatusServiceUnavailable
		}
		return 0
	}
	if code := runDrain(t, pool, engine); code != 0 || len(engine.published) != 1 {
		t.Fatalf("exit %d calls %v", code, engine.calls)
	}
}

func TestRebuiltIndexFromAnotherHistoryIsNotPublished(t *testing.T) {
	for name, position := range map[string]search.JobsPosition{
		"another source":  {Instance: "candidate", Source: "elsewhere", Seq: 1, Guarded: true},
		"past the log":    {Instance: "candidate", Source: "origin", Seq: 9, Guarded: true},
		"negative cursor": {Instance: "candidate", Source: "origin", Seq: 1, After: -1, Guarded: true},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			engine := newFakeSearchDB(t, serving(4))
			b := seedBehind(t, pool, engine)
			engine.rebuilt = &fakeIndex{position: position}
			logs := captureLog(t)
			if code := runDrain(t, pool, engine); code != 1 {
				t.Fatalf("exit %d\n%s", code, logs)
			}
			if len(engine.published)+len(engine.rebuilt.saves)+len(engine.rebuilt.indexed) != 0 ||
				!slices.Equal(engine.indexed, []int64{b.waiting}) {
				t.Fatalf("calls %v", engine.calls)
			}
		})
	}
}

// A pause or the end of the run stops it before the live index is touched; the
// next run resumes after the last saved page.
func TestRebuiltIndexCatchUpStopsAndResumes(t *testing.T) {
	for name, want := range map[string]error{"pause": errDrainPaused, "cancel": context.Canceled} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			engine := newFakeSearchDB(t, serving(4))
			seedBehind(t, pool, engine)
			rebuilt := engine.rebuilt
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			opt := replayOptions() // two IDs to a page
			if errors.Is(want, context.Canceled) {
				engine.onCall = func(call string) {
					if call == "rebuilt save" {
						cancel()
					}
				}
			} else {
				opt.Stop = func() bool { return len(rebuilt.saves) > 0 }
			}
			_, err := beginRecovery(ctx, pool, engine.url, "test", search.NewClient(engine.url, "test"), -1, opt)
			if !errors.Is(err, want) || slices.Contains(engine.calls, "read") || len(engine.published) != 0 {
				t.Fatalf("%v calls %v", err, engine.calls)
			}
			engine.onCall = nil
			openRecovery(t, pool, engine)
			var seqs []int64
			for _, c := range rebuilt.saves {
				seqs = append(seqs, c.Seq)
			}
			if !slices.Equal(seqs, []int64{3, 4, 4}) || len(engine.published) != 1 {
				t.Fatalf("saved %v published %+v", seqs, engine.published)
			}
		})
	}
}
