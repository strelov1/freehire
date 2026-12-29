package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/worker"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// During a blue-green SearchDB upgrade FREEHIRE_SEARCHDB_RELEASE names this
// drain's release and MEILI_URL the rollout gateway. The writer release consumes
// the queues as before. The standby release follows searchdb_dirty through the
// gateway's /r/<release> route and never claims a queue row.

var releaseName = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// claimAs identifies this process to the trigger that keeps one release
// consuming the queues. It must run before the database pool opens.
func claimAs(release string) error {
	if !releaseName.MatchString(release) {
		return errors.New("FREEHIRE_SEARCHDB_RELEASE must be a release name from the manifest")
	}
	options := strings.TrimSpace(os.Getenv("PGOPTIONS") + " -c freehire.searchdb_release=" + release)
	return os.Setenv("PGOPTIONS", options)
}

// writerRole is this process's claim to own index writes. The zero value is a
// server without a rollout.
type writerRole struct {
	release   string
	epoch     int64
	unaudited bool // this pass skips the recovery audit
}

// writerAuditEvery spaces the writer's audit under -follow: each pass would
// otherwise spend its whole audit budget, where a timer ran it once a run.
const writerAuditEvery = time.Minute

// check refuses an acknowledgement after ownership moved. The caller's
// transaction holds off the next change until it commits.
func (w writerRole) check(ctx context.Context, tx pgx.Tx) error {
	if w.release == "" {
		return nil
	}
	if err := rollout.LockWrites(ctx, tx); err != nil {
		return err
	}
	state, err := rollout.Load(ctx, tx)
	if err != nil {
		return err
	}
	if state.Writer != w.release || state.Epoch != w.epoch {
		return fmt.Errorf("SearchDB writer role moved to %q at epoch %d", state.Writer, state.Epoch)
	}
	return nil
}

// handedOver reports that a handoff paused writes or moved ownership, so a run
// in progress should let go of the queues. An unreadable state does not stop it.
func (w writerRole) handedOver(ctx context.Context, q rollout.Querier) bool {
	if w.release == "" {
		return false
	}
	state, err := rollout.Load(ctx, q)
	return err == nil && (state.Phase == rollout.Promoting || state.Writer != w.release || state.Epoch != w.epoch)
}

// claimMark is this release's pending mark of a claimed job. An acknowledgement
// clears it only if the job was not marked again meanwhile.
type claimMark struct{ job, revision int64 }

// marks reads this release's pending marks for claimed jobs, before any of
// their rows are read.
func (w writerRole) marks(ctx context.Context, pool *pgxpool.Pool, jobs []int64) (map[int64]int64, error) {
	if w.release == "" || len(jobs) == 0 {
		return nil, nil
	}
	rows, err := pool.Query(ctx, "SELECT job_id, revision FROM searchdb_dirty WHERE target=$1 AND job_id = ANY($2::bigint[])", w.release, jobs)
	if err != nil {
		return nil, fmt.Errorf("read SearchDB marks: %w", err)
	}
	marks := map[int64]int64{}
	var job, revision int64
	_, err = pgx.ForEachRow(rows, []any{&job, &revision}, func() error {
		marks[job] = revision
		return nil
	})
	return marks, err
}

// clear forgets marks the engine has now applied. Rows another transaction is
// marking stay, so this never waits on a crawler.
func (w writerRole) clear(ctx context.Context, tx pgx.Tx, marks []claimMark) error {
	if w.release == "" || len(marks) == 0 {
		return nil
	}
	jobs, revisions := make([]int64, len(marks)), make([]int64, len(marks))
	for i, m := range marks {
		jobs[i], revisions[i] = m.job, m.revision
	}
	_, err := tx.Exec(ctx, `
		WITH applied AS MATERIALIZED (
			SELECT d.job_id FROM searchdb_dirty d
			JOIN unnest($2::bigint[], $3::bigint[]) AS s(job_id, revision)
				ON s.job_id = d.job_id AND s.revision = d.revision
			WHERE d.target = $1 FOR UPDATE OF d SKIP LOCKED)
		DELETE FROM searchdb_dirty d USING applied a WHERE d.target = $1 AND d.job_id = a.job_id`,
		w.release, jobs, revisions)
	return err
}

// runRollout runs this release's current role once, or keeps running it with
// follow until the process is stopped.
func runRollout(ctx context.Context, cfg config.Settings, pool *pgxpool.Pool, release string, follow bool,
	interval time.Duration, loadedAt int64) int {
	var standby *follower
	defer func() {
		if standby != nil {
			standby.close()
		}
	}()
	role := ""
	var audited time.Time
	drainAs := func(owner writerRole) int {
		owner.unaudited = time.Since(audited) < writerAuditEvery
		if !owner.unaudited {
			audited = time.Now()
		}
		return drain(ctx, cfg, pool, loadedAt, owner)
	}
	for {
		code, busy := 0, false
		state, err := rollout.Load(ctx, pool)
		next := ""
		switch {
		case errors.Is(err, rollout.ErrNotInstalled):
			next = "the only release (" + err.Error() + ")"
			code = drainAs(writerRole{})
		case err != nil:
			log.Printf("search-drain: rollout state: %v", err)
			code = 1
		case state.Writer == release:
			next = "writer at epoch " + strconv.FormatInt(state.Epoch, 10)
			// The coordinator pauses the writer while it hands over.
			if state.Phase != rollout.Promoting {
				// A change that queued nothing still reaches this engine.
				if err := rollout.QueueOrphans(ctx, pool, release); err != nil {
					log.Printf("search-drain: %v", err)
					code = 1
				} else {
					code = drainAs(writerRole{release: release, epoch: state.Epoch})
				}
			}
		case state.Active() && state.Candidate == release:
			next = "standby of " + state.Writer
			if worker.Paused(ctx, cfg.RedisURL, worker.SearchDrainJob) {
				break
			}
			if standby == nil {
				standby, err = newFollower(ctx, pool, release, cfg.MeiliURL, cfg.MeiliKey)
			}
			if err == nil {
				busy, err = standby.round(ctx, state)
			}
			if errors.Is(err, errLostLock) {
				// The next round takes the lock again on a new connection.
				standby.close()
				standby = nil
			}
			if err != nil && ctx.Err() == nil {
				log.Printf("search-drain: follow %s: %v", release, err) //nolint:gosec // a checked release name
				code = 1
			}
		default:
			next = "idle: neither writer nor standby"
		}
		if next != "" && next != role {
			log.Printf("search-drain: release %s is %s", release, next) //nolint:gosec // a checked release name
			role = next
		}
		if state.Candidate != release && standby != nil {
			standby.close()
			standby = nil
		}
		if !follow {
			return code
		}
		if busy && code == 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(interval):
		}
	}
}

// withRoleHeaders identifies the writer drain to the gateway.
func withRoleHeaders(ctx context.Context, role writerRole) context.Context {
	if role.epoch == 0 {
		return ctx
	}
	return search.WithRolloutHeader(ctx, rollout.EpochHeader, strconv.FormatInt(role.epoch, 10))
}
