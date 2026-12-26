//go:build integration

// Integration tests for the ownership scope of the employer close/delete/reopen statements,
// called on the repository directly. Service and handler tests settle ownership with BySlug
// before these run, so only a test that skips BySlug can notice a statement whose own
// created_by / source predicate was dropped or loosened.
// Run with: go test -tags=integration ./internal/ingest/employer/
package employer_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/ingest/employer"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

type scopeFixture struct {
	pool   *pgxpool.Pool
	repo   *employer.QueriesRepository
	actorA int64
	actorB int64
}

// newScopeFixture seeds two companies, each with an active account and its holder.
func newScopeFixture(t *testing.T) scopeFixture {
	t.Helper()
	pool := testdb.Pool(t)
	f := scopeFixture{
		pool:   pool,
		repo:   employer.NewQueriesRepository(db.New(pool), pool),
		actorA: testdb.User(t, pool, "hr@acme.test"),
		actorB: testdb.User(t, pool, "hr@globex.test"),
	}
	f.account(t, f.actorA, "acme", "Acme")
	f.account(t, f.actorB, "globex", "Globex")
	return f
}

func (f scopeFixture) account(t *testing.T, userID int64, slug, name string) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO company_accounts (user_id, company_slug, company_name, work_email, status, verified_at, email_confirmed_at)
		VALUES ($1, $2, $3, 'hr@' || $2 || '.test', 'active', now(), now())`, userID, slug, name); err != nil {
		t.Fatalf("seed account %s: %v", slug, err)
	}
}

// job inserts a vacancy authored by createdBy under source. A closed job carries
// employer_closed, the one reason Reopen undoes. updated_at starts a day back so a write to
// the row cannot go unnoticed.
func (f scopeFixture) job(t *testing.T, slug, source, company, companySlug string, createdBy int64, closed bool) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `
		INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug, created_by,
		                  closed_at, closed_reason, updated_at)
		VALUES ($1, 'ext:' || $2, '', 'Platform Engineer', $3, $4, $2, $5,
		        CASE WHEN $6 THEN now() - interval '1 hour' END,
		        CASE WHEN $6 THEN 'employer_closed' ELSE '' END,
		        now() - interval '1 day')`,
		source, slug, company, companySlug, createdBy, closed); err != nil {
		t.Fatalf("seed job %s: %v", slug, err)
	}
}

// resetOutboxes forgets whatever seeding enqueued, so a row found afterwards was written by
// the statement under test.
func (f scopeFixture) resetOutboxes(t *testing.T) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `TRUNCATE search_outbox, search_delete_outbox`); err != nil {
		t.Fatalf("clear outboxes: %v", err)
	}
}

func (f scopeFixture) queueDelete(t *testing.T, slug string) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`INSERT INTO search_delete_outbox (job_id) SELECT id FROM jobs WHERE public_slug = $1`, slug); err != nil {
		t.Fatalf("queue delete for %s: %v", slug, err)
	}
}

type jobState struct {
	ClosedAt     *string
	ClosedReason string
	UpdatedAt    string
	DeleteQueued bool
	IndexQueued  bool
}

func (f scopeFixture) state(t *testing.T, slug string) jobState {
	t.Helper()
	var s jobState
	if err := f.pool.QueryRow(context.Background(), `
		SELECT closed_at::text, closed_reason, updated_at::text,
		       EXISTS (SELECT 1 FROM search_delete_outbox WHERE job_id = jobs.id),
		       EXISTS (SELECT 1 FROM search_outbox WHERE job_id = jobs.id)
		FROM jobs WHERE public_slug = $1`, slug).
		Scan(&s.ClosedAt, &s.ClosedReason, &s.UpdatedAt, &s.DeleteQueued, &s.IndexQueued); err != nil {
		t.Fatalf("read job %s: %v", slug, err)
	}
	return s
}

// states snapshots every seeded job, so work queued for a job other than the target is seen too.
func (f scopeFixture) states(t *testing.T) map[string]jobState {
	t.Helper()
	all := make(map[string]jobState, len(jobScopeSlugs))
	for _, slug := range jobScopeSlugs {
		all[slug] = f.state(t, slug)
	}
	return all
}

var jobScopeSlugs = []string{"a-own", "b-own", "a-ats", "a-greenhouse"}

// jobScopeOps are the three statements under test, each with the state its target starts in.
var jobScopeOps = []struct {
	name   string
	closed bool // the seeded jobs start closed by the employer
	call   func(ctx context.Context, r *employer.QueriesRepository, actor int64, slug string) (bool, error)
	// want holds on the actor's own job once the call took effect.
	want func(t *testing.T, got jobState)
}{
	{
		name: "Close",
		call: func(ctx context.Context, r *employer.QueriesRepository, actor int64, slug string) (bool, error) {
			return false, r.Close(ctx, actor, slug)
		},
		want: func(t *testing.T, got jobState) {
			t.Helper()
			if got.ClosedAt == nil || got.ClosedReason != "employer_closed" || !got.DeleteQueued || got.IndexQueued {
				t.Errorf("closed own job = %+v, want closed as employer_closed with a delete queued", got)
			}
		},
	},
	{
		name: "Delete",
		call: func(ctx context.Context, r *employer.QueriesRepository, actor int64, slug string) (bool, error) {
			return false, r.Delete(ctx, actor, slug)
		},
		want: func(t *testing.T, got jobState) {
			t.Helper()
			if got.ClosedAt == nil || got.ClosedReason != "employer_deleted" || !got.DeleteQueued || got.IndexQueued {
				t.Errorf("deleted own job = %+v, want closed as employer_deleted with a delete queued", got)
			}
		},
	},
	{
		name:   "Reopen",
		closed: true,
		call: func(ctx context.Context, r *employer.QueriesRepository, actor int64, slug string) (bool, error) {
			return r.Reopen(ctx, actor, slug)
		},
		want: func(t *testing.T, got jobState) {
			t.Helper()
			if got.ClosedAt != nil || got.ClosedReason != "" || got.DeleteQueued || !got.IndexQueued {
				t.Errorf("reopened own job = %+v, want open, no pending delete, queued for the index", got)
			}
		},
	},
}

func TestEmployerJobScope(t *testing.T) {
	for _, op := range jobScopeOps {
		t.Run(op.name, func(t *testing.T) {
			ctx := context.Background()

			// seed builds a fresh world: A's own vacancy, B's vacancy, and two postings of
			// company A that A's actor authored too (a manual one and an ingested ATS one), so
			// only source separates them from a-own.
			seed := func(t *testing.T) scopeFixture {
				t.Helper()
				f := newScopeFixture(t)
				f.job(t, "a-own", "employer", "Acme", "acme", f.actorA, op.closed)
				f.job(t, "b-own", "employer", "Globex", "globex", f.actorB, op.closed)
				f.job(t, "a-ats", "manual", "Acme", "acme", f.actorA, op.closed)
				f.job(t, "a-greenhouse", "greenhouse", "Acme", "acme", f.actorA, op.closed)
				f.resetOutboxes(t)
				if op.closed {
					// A reopened row must lose its pending delete; one that stays closed keeps it.
					for _, slug := range jobScopeSlugs {
						f.queueDelete(t, slug)
					}
				}
				return f
			}

			for _, slug := range []string{"b-own", "a-ats", "a-greenhouse"} {
				t.Run("leaves "+slug+" untouched", func(t *testing.T) {
					f := seed(t)
					before := f.states(t)
					if op.closed && !before[slug].DeleteQueued {
						t.Fatalf("seed: %s has no pending delete to lose", slug)
					}

					reopened, err := op.call(ctx, f.repo, f.actorA, slug)
					if err != nil {
						t.Fatalf("%s(%s) as A: %v", op.name, slug, err)
					}
					if reopened {
						t.Errorf("%s(%s) as A reported a change", op.name, slug)
					}
					if after := f.states(t); !reflect.DeepEqual(after, before) {
						t.Errorf("%s(%s) as A changed a row or an outbox:\n before %+v\n after  %+v", op.name, slug, before, after)
					}
				})
			}

			t.Run("acts on a-own", func(t *testing.T) {
				f := seed(t)
				before := f.state(t, "a-own")

				changed, err := op.call(ctx, f.repo, f.actorA, "a-own")
				if err != nil {
					t.Fatalf("%s(a-own) as A: %v", op.name, err)
				}
				if op.name == "Reopen" && !changed {
					t.Error("Reopen(a-own) as A returned false")
				}
				after := f.state(t, "a-own")
				if after.UpdatedAt == before.UpdatedAt {
					t.Errorf("%s(a-own) did not touch the row", op.name)
				}
				op.want(t, after)
			})
		})
	}
}
