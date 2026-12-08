//go:build integration

// Integration test for the Postgres-backed Repository: every method is a one-line delegate
// to a generated query, so only a real Postgres can show each one reaches the right row and
// stays owner-scoped. WithBaseSeedLock is checked for what the handler-level race test cannot
// show on its own: that a second caller on the same user waits for the first. Run with:
// go test -tags=integration ./internal/candidate/cv/
package cv

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestQueriesRepositoryAgainstPostgres(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	var user, other int64
	for _, u := range []*int64{&user, &other} {
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (email) VALUES ($1) RETURNING id`, uuid.NewString()+"@cv.test").Scan(u); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	var job int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO jobs (source, external_id, url, title, public_slug, description)
		 VALUES ('test', 'ext-1', 'https://e.test/1', 'Backend Engineer', 'ext-1', 'Go, Postgres') RETURNING id`).Scan(&job); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	r := NewQueriesRepositoryWithLocks(db.New(pool), pool)

	base, err := r.Create(ctx, user, "Base", "berlin", []byte(`{"name":"Ada"}`))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := r.Get(ctx, base.ID, other); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("foreign Get: got %v, want ErrNoRows", err)
	}
	if got, err := r.Get(ctx, base.ID, user); err != nil || got.Title != "Base" {
		t.Fatalf("Get: %+v, %v", got, err)
	}
	if b, err := r.GetBase(ctx, user); err != nil || b.ID != base.ID {
		t.Fatalf("GetBase: %+v, %v", b, err)
	}
	copyRow, err := r.Duplicate(ctx, base.ID, user, "Copy")
	if err != nil || copyRow.Title != "Copy" {
		t.Fatalf("Duplicate: %+v, %v", copyRow, err)
	}
	if l, err := r.ListBases(ctx, user); err != nil || len(l) != 2 {
		t.Fatalf("ListBases: %d rows, %v", len(l), err)
	}

	tailored, err := r.CreateTailored(ctx, user, job, base.ID, "For Acme", "berlin", []byte(`{}`))
	if err != nil {
		t.Fatalf("CreateTailored: %v", err)
	}
	if _, err := r.GetTailoredForJob(ctx, other, job); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("foreign GetTailoredForJob: got %v, want ErrNoRows", err)
	}
	if got, err := r.GetTailoredForJob(ctx, user, job); err != nil || got.ID != tailored.ID {
		t.Fatalf("GetTailoredForJob: %+v, %v", got, err)
	}
	if l, err := r.ListTailored(ctx, user); err != nil || len(l) != 1 {
		t.Fatalf("ListTailored: %d rows, %v", len(l), err)
	}
	for name, set := range map[string]func(ctx context.Context) (int64, error){
		"SetSession":     func(ctx context.Context) (int64, error) { return r.SetSession(ctx, tailored.ID, user, "sess-1") },
		"SetTracerLinks": func(ctx context.Context) (int64, error) { return r.SetTracerLinks(ctx, tailored.ID, user, true) },
		"SetAutopilotReport": func(ctx context.Context) (int64, error) {
			return r.SetAutopilotReport(ctx, tailored.ID, user, []byte(`[{"requirement":"Go","outcome":"met"}]`))
		},
		"MergeAutopilotEntry": func(ctx context.Context) (int64, error) {
			return r.MergeAutopilotEntry(ctx, tailored.ID, user, []byte(`{"requirement":"SQL","outcome":"met"}`))
		},
	} {
		if n, err := set(ctx); err != nil || n != 1 {
			t.Fatalf("%s: %d rows, %v", name, n, err)
		}
		if n, err := set(ctx); err != nil || n != 1 { // twice: the merge must append, not fail on a second entry
			t.Fatalf("%s again: %d rows, %v", name, n, err)
		}
	}

	d, err := r.UpsertAppearanceDefaults(ctx, user, "berlin", []byte(`{}`), []byte(`{}`))
	if err != nil || d.TemplateID != "berlin" {
		t.Fatalf("UpsertAppearanceDefaults: %+v, %v", d, err)
	}
	// The column is jsonb, so Postgres re-renders the document: compare it as JSON, not text.
	if d, err := r.UpsertAppearanceDefaults(ctx, user, "berlin", []byte(`{"accent":"red"}`), []byte(`{}`)); err != nil || !bytes.Equal(d.Style, []byte(`{"accent": "red"}`)) {
		t.Fatalf("UpsertAppearanceDefaults again: %s, %v", d.Style, err)
	}
	if d, err := r.GetAppearanceDefaults(ctx, user); err != nil || !bytes.Equal(d.Style, []byte(`{"accent": "red"}`)) {
		t.Fatalf("GetAppearanceDefaults: %s, %v", d.Style, err)
	}

	if n, err := r.Delete(ctx, tailored.ID, other); err != nil || n != 0 {
		t.Fatalf("foreign Delete: %d rows, %v", n, err)
	}
	if n, err := r.Delete(ctx, copyRow.ID, user); err != nil || n != 1 {
		t.Fatalf("Delete: %d rows, %v", n, err)
	}
}

// The lock is per user: while one transaction holds it, another on the same user waits, and
// one on a different user does not.
func TestWithBaseSeedLockSerializesPerUser(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	var user, other int64
	for _, u := range []*int64{&user, &other} {
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (email) VALUES ($1) RETURNING id`, uuid.NewString()+"@lock.test").Scan(u); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	r := NewQueriesRepositoryWithLocks(db.New(pool), pool)

	lockCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	held, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	releaseHolder := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseHolder)
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	go func() {
		firstDone <- r.WithBaseSeedLock(lockCtx, user, func(Repository) error { close(held); <-release; return nil })
	}()
	select {
	case <-held:
	case err := <-firstDone:
		t.Fatalf("first lock was never taken: %v", err)
	}
	acquired := make(chan struct{})
	go func() {
		secondDone <- r.WithBaseSeedLock(lockCtx, user, func(Repository) error { close(acquired); return nil })
	}()
	select {
	case <-acquired:
		t.Fatal("a second lock on the same user was taken while the first was held")
	case err := <-secondDone:
		t.Fatalf("second lock failed instead of waiting: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := r.WithBaseSeedLock(lockCtx, other, func(Repository) error { return nil }); err != nil {
		t.Fatalf("another user's lock waited or failed: %v", err)
	}
	releaseHolder()
	select {
	case <-acquired:
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("second lock failed after the first was released: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting lock was never taken after the first was released")
	}

	// A repository built without a pool runs the body unlocked, and still hands it a working
	// repository: this is the wiring of every caller that only reads CVs.
	unlocked := NewQueriesRepository(db.New(pool))
	if err := unlocked.WithBaseSeedLock(ctx, user, func(in Repository) error {
		_, err := in.GetBase(ctx, user)
		return err
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("unlocked body: got %v, want ErrNoRows from GetBase", err)
	}
	// And fn's error is returned, so a failed seed rolls the transaction back.
	boom := errors.New("boom")
	if err := r.WithBaseSeedLock(ctx, user, func(Repository) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("fn's error: got %v, want boom", err)
	}
}
