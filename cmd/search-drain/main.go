// Command search-drain is the standalone incremental facet-search worker. It drains the
// search_outbox queue: each wave of jobs cmd/ingest queued (new or content-changed) is
// pushed into the live Meilisearch `jobs` index as one batch, then the wave's outbox
// entries are deleted. It drains what is queued and exits, non-zero when the run had any
// failures or dead-letters. It is the incremental sibling of cmd/embed and the only
// routine path to the index: the full `reindex` swap-rebuild is a by-hand step after a
// backfill (internal/search/searchdrain/AGENTS.md).
//
// Routing every write through one outbox collapses however many boards changed in a
// window into one Meilisearch task; a task per board forced a full index re-merge each.
//
// With FREEHIRE_SEARCHDB=1 a run first publishes the jobs index that cmd/reindex rebuilt
// beside the live one, once it has replayed into it what was acknowledged since (rebuilt.go).
//
// With -cleanup it runs the daily housekeeping instead (cleanup.go): it deletes the queued
// entries no drain can ever take, and touches no index.
//
// During a blue-green SearchDB upgrade FREEHIRE_SEARCHDB_RELEASE names the release this
// drain belongs to: it works as the writer or follows as the standby (rollout.go).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

func main() {
	worker.Main(run)
}

func run() int {
	housekeeping := flag.Bool("cleanup", false, "delete queued entries no drain can take, then exit")
	loadedAt := flag.Int64("loaded-at", -1, "SearchDB only: the searchdb_origin high_water read before a dump was taken and imported, "+
		"for an index with no saved position (0 replays the whole log)")
	follow := flag.Bool("follow", false, "during a SearchDB rollout, keep running in this release's role")
	interval := flag.Duration("interval", time.Second, "pause between -follow passes")
	flag.Parse()
	if *loadedAt < -1 || (*loadedAt >= 0 && !search.SearchDBEnabled()) {
		log.Print("config: -loaded-at takes a position of 0 or more and needs FREEHIRE_SEARCHDB=1")
		return 1
	}
	if *follow && *loadedAt >= 0 {
		log.Print("config: -loaded-at is for one run: load the position, then start -follow")
		return 1
	}
	release := os.Getenv("FREEHIRE_SEARCHDB_RELEASE")
	if release != "" {
		if err := claimAs(release); err != nil {
			log.Printf("config: %v", err)
			return 1
		}
	}

	ctx, cfg, pool, closePool, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer closePool()

	if *housekeeping {
		return cleanup(ctx, db.New(pool))
	}

	// Bootstrap owns config + pool, so this required-config check lands just after the
	// pool opens (mirrors cmd/embed). Without a Meili key the worker has nothing to
	// index into.
	if cfg.MeiliKey == "" {
		log.Print("config: MEILI_MASTER_KEY is required")
		return 1
	}

	if release != "" && search.SearchDBEnabled() {
		return runRollout(ctx, cfg, pool, release, *follow, *interval, *loadedAt)
	}
	if *follow {
		log.Print("config: -follow needs FREEHIRE_SEARCHDB=1 and FREEHIRE_SEARCHDB_RELEASE")
		return 1
	}
	return drain(ctx, cfg, pool, *loadedAt, writerRole{})
}

// drain runs one pass over both queues as the given writer.
func drain(ctx context.Context, cfg config.Settings, pool *pgxpool.Pool, loadedAt int64, role writerRole) int {
	ctx = withRoleHeaders(ctx, role)
	if role.release != "" && os.Getenv("FREEHIRE_SEARCHDB_ROLLBACK") == "1" {
		log.Print("search-drain: FREEHIRE_SEARCHDB_ROLLBACK cannot be combined with a SearchDB rollout")
		return 1
	}
	dcfg := config.LoadSearchDrain()
	var rollback *rollbackWrites
	var recovery *drainRecovery
	var err error
	opt := searchdrain.RunOptions{
		BatchSize:    dcfg.BatchSize,
		LeaseSeconds: dcfg.LeaseSeconds,
		MaxAttempts:  dcfg.MaxAttempts,
		CallTimeout:  dcfg.CallTimeout,
		MaxPerRun:    dcfg.MaxPerRun,
		Stop: func() bool {
			return (rollback != nil && rollback.failed) || (recovery != nil && recovery.restarted) ||
				worker.Paused(ctx, cfg.RedisURL, worker.SearchDrainJob) || role.handedOver(ctx, pool)
		},
	}

	// Before the mirror is even looked at: it confirmed everything replayed here, and while it
	// is down reads must still open. Only its settings are checked first, before the key is sent.
	if search.SearchDBEnabled() {
		if opt.Stop() {
			return 0
		}
		if err := search.CheckRollbackConfig(cfg.MeiliURL, cfg.MeiliKey); err != nil {
			log.Printf("config: %v", err)
			return 1
		}
		var options []recoveryOption
		if role.unaudited {
			options = append(options, withoutAudit)
		}
		recovery, err = beginRecovery(ctx, pool, cfg.MeiliURL, cfg.MeiliKey, search.NewClient(cfg.MeiliURL, cfg.MeiliKey), loadedAt, opt, options...)
		if errors.Is(err, errDrainPaused) {
			return 0
		}
		if err != nil {
			log.Printf("search-drain: recovery: %v", err)
			return 1
		}
		defer recovery.close()
		recovery.role = role
	}

	var client *search.Client
	if client, rollback, err = drainClients(ctx, cfg.MeiliURL, cfg.MeiliKey); err != nil {
		log.Printf("search-drain: %v", err)
		return 1
	}
	if err := rollback.checkFacetQueue(ctx, newDBFacetdRetryStore(pool)); err != nil {
		log.Printf("search-drain: %v", err)
		return 1
	}
	q := db.New(pool)

	facetd, err := newFacetd(db.New(pool))
	if err != nil {
		log.Printf("config: %v", err)
		return 1
	}
	store := newDBStore(pool)
	removalStore := newDeletionStore(pool)
	store.recovery, removalStore.recovery = recovery, recovery
	runner := searchdrain.Runner{
		Store:   store,
		Indexer: searchIndexer{client: client, q: q, mirror: facetd.mirror(), rollback: rollback},
	}

	// Alternate one wave of each queue so an indexing backlog cannot hold up
	// removals. A short indexing wave ends its pass; removals are rechecked while
	// an indexing backlog keeps this invocation running.
	deletions := searchdrain.DeletionRunner{
		Store:   removalStore,
		Deleter: facetDeleter{client: client, q: db.New(pool), mirror: facetd.mirror(), rollback: rollback},
	}
	stats, del, err := searchdrain.Drain(ctx, runner, deletions, opt)
	if err != nil {
		log.Printf("search-drain: %v", err)
		return 1
	}

	var checkpointErr error
	if recovery != nil {
		checkpointErr = recovery.finish(ctx)
	}

	if facetd.mirror() != nil {
		facetd.retry(ctx, newDBFacetdRetryStore(pool), opt)
	}
	if checkpointErr != nil {
		log.Printf("search-drain: checkpoint: %v", checkpointErr)
	}
	if rollback != nil && rollback.failed {
		log.Print("search-drain: incomplete mirror, retry after lease expiry")
		return 1
	}
	if checkpointErr != nil {
		return 1
	}

	log.Printf("search-drain done: indexed=%d deleted=%d failed=%d dead_lettered=%d",
		stats.Indexed, del.Deleted, stats.Failed+del.Failed, stats.DeadLettered+del.DeadLettered)
	if recovery != nil && recovery.rebuildErr != nil {
		return 1
	}
	return worker.ExitCode(stats.Failed+del.Failed, stats.DeadLettered+del.DeadLettered)
}

// facetdSetup is the optional facetd mirror (FACETD_URL); the zero value is "off".
type facetdSetup struct {
	client *search.FacetdClient
	m      *facetdMirror
	q      *db.Queries
}

// defaultFacetdTimeout bounds one facetd write. A wave of 40,000 documents takes facetd 5 to 30 s,
// and after one that misses the timeout the retry pass reads and sends that wave and every later
// one again: 51 minutes at the end of a run of four, at 10 s (2026-12-24).
const defaultFacetdTimeout = 2 * time.Minute

// newFacetd reads FACETD_URL and FACETD_WRITE_TIMEOUT. Unset URL: no facetd calls and no queue
// writes.
func newFacetd(q *db.Queries) (facetdSetup, error) {
	if search.SearchDBEnabled() {
		return facetdSetup{}, nil
	}
	url := os.Getenv("FACETD_URL")
	if url == "" {
		return facetdSetup{}, nil
	}
	timeout := defaultFacetdTimeout
	if v := os.Getenv("FACETD_WRITE_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return facetdSetup{}, fmt.Errorf("FACETD_WRITE_TIMEOUT %q: want a positive duration like 90s", v)
		}
		timeout = d
	}
	c := search.NewFacetdClient(url, &http.Client{})
	return facetdSetup{
		client: c,
		q:      q,
		m:      &facetdMirror{client: c, queue: dbFacetdQueue{q}, timeout: timeout},
	}, nil
}

// mirror is nil when facetd is off, which the mirror's methods accept.
func (f facetdSetup) mirror() *facetdMirror { return f.m }

// retry runs the retry pass after the Meilisearch passes and publishes the metrics.
func (f facetdSetup) retry(ctx context.Context, store facetdRetryStore, opt searchdrain.RunOptions) {
	if f.m == nil {
		return
	}
	facetdRetry{store: store, facetd: f.client, build: docBuilder{f.q}.build, mirror: f.m}.Run(ctx, opt)
	publishFacetdMetrics(ctx, store, f.m.failures.Load())
}
