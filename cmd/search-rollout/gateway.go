package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/search/rollout"
)

const (
	maxRequest  = 128 << 20
	maxReply    = 70 << 20
	readTimeout = 30 * time.Second
	// Large batches take minutes on a full catalogue, a swap longer: it
	// prepares the new index before exchanging it.
	writeTimeout = 10 * time.Minute
	swapTimeout  = 2 * time.Hour
	// A view older than this no longer proves the candidate is fit.
	viewMaxAge = 2 * time.Second
	// recordTimeout bounds recording the jobs a full write names, thousands a wave.
	recordTimeout = 10 * time.Second
	// capsTimeout bounds asking a standby for its capabilities.
	capsTimeout = 10 * time.Second
)

type gatewayOptions struct {
	maxLag      time.Duration // oldest unapplied change a serving candidate may have
	heartbeat   time.Duration // follower silence that withdraws the candidate
	maxExclude  int           // pending removals a read can exclude by filter
	shadowEvery uint64        // shadow one in N writer reads
	refresh     time.Duration
	// attempt bounds one engine read that another engine could answer instead.
	attempt time.Duration
	// maxMismatch is the share of comparisons that may differ before the
	// candidate is withdrawn.
	maxMismatch float64
}

type view struct {
	state   rollout.State
	targets map[string]rollout.Target
	at      time.Time
}

// step identifies one observation step. Replies served under an earlier one
// neither count in a later step nor withdraw its candidate.
type step struct {
	epoch   int64
	stepped time.Time
}

func (v *view) step() step { return step{v.state.Epoch, v.state.SteppedAt} }

// servingCandidate names the release that may serve a cohort or stand in for
// the writer. A shadow-only candidate cannot change a cached answer.
func (v *view) servingCandidate() string {
	s := v.state
	if !s.Active() || s.Share == 0 && (!s.CandidateProven || s.Withdrawn) {
		return ""
	}
	return s.Candidate
}

type reply struct {
	status      int
	contentType string
	body        []byte
}

func (r reply) ok() bool { return r.status == http.StatusOK || r.status == http.StatusAccepted }

// sender performs one read against a release over either transport.
type sender func(ctx context.Context, release string, body []byte) (reply, error)

type gateway struct {
	pool *pgxpool.Pool
	// writes holds one connection per forwarded write until the engine answers,
	// apart from pool so a stuck engine cannot starve reads of it.
	writes  *pgxpool.Pool
	names   []string // sorted releases; the index is encoded into task IDs
	engines map[string]rollout.Engine
	natives map[string]*nativePool
	key     []byte
	client  *http.Client
	options gatewayOptions

	view     atomic.Pointer[view]
	failures atomic.Int32
	// Reads the writer failed in a row and the standby answered, and when to
	// ask the writer again.
	writerFailures atomic.Int32
	writerProbe    atomic.Int64
	// rehidden counts the writes that hid a job again (hidden.go).
	rehidden atomic.Int64
	sampled  atomic.Uint64
	shadows  chan shadowRead
	// reloading serializes reads of the route, so an earlier one never
	// replaces a later view.
	reloading sync.Mutex
	// Keep snapshots in order without blocking observations during the UPDATE.
	flushing sync.Mutex

	mu      sync.Mutex
	jobsFit bool
	fitness uint64
	backlog string // last reason the serving candidate exceeded a queue limit
	stats   stats
	epoch   int64
	stepped time.Time
	changed bool
	// id names this process in searchdb_writes; inflight numbers the writes it
	// still waits for, out of sent, and answered those that have an answer but
	// still their record. fencing marks the releases a barrier is running for.
	id       string
	sent     int64
	inflight map[int64]bool
	answered map[int64]bool
	fencing  map[string]bool
}

// shadowRead is a served read to repeat on the other release and compare.
type shadowRead struct {
	path, candidate, served string
	request, reply          []byte
	indexes                 []string
	send                    sender
	hidden                  []int64
	step                    step
}

func newGateway(pool, writes *pgxpool.Pool, manifest rollout.Manifest, key string, options gatewayOptions) (*gateway, error) {
	g := &gateway{
		pool:     pool,
		writes:   writes,
		id:       rand.Text(),
		inflight: map[int64]bool{},
		answered: map[int64]bool{},
		fencing:  map[string]bool{},
		names:    manifest.Names(),
		engines:  map[string]rollout.Engine{},
		natives:  map[string]*nativePool{},
		key:      []byte(key),
		client: &http.Client{Transport: &http.Transport{
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     90 * time.Second,
		}},
		options: options,
		shadows: make(chan shadowRead, 64),
	}
	for _, name := range g.names {
		engine, err := manifest.Engine(name)
		if err != nil {
			return nil, err
		}
		g.engines[name] = engine
		release, _ := manifest.Release(name)
		g.natives[name] = &nativePool{addr: release.Native, key: engine.Key, idle: make(chan net.Conn, 64)}
	}
	return g, nil
}

// run refreshes the view, flushes observations and serves shadow reads until ctx ends.
func (g *gateway) run(ctx context.Context) {
	var workers sync.WaitGroup
	for range 4 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case read := <-g.shadows:
					g.shadow(ctx, read)
				}
			}
		}()
	}
	// Apart from the observations: a fence waits for the engine to finish the
	// writes it admitted.
	workers.Add(1)
	go func() {
		defer workers.Done()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if err := g.fenceOff(ctx, &workers); err != nil && ctx.Err() == nil {
					log.Printf("search-rollout: %v", err)
				}
			}
		}
	}()
	// Apart from reload: a handoff holds the row while it marks, and reads must
	// keep seeing fresh state meanwhile.
	workers.Add(1)
	go func() {
		defer workers.Done()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				bounded, cancel := context.WithTimeout(ctx, viewMaxAge)
				g.flush(bounded)
				if err := g.confirmHidden(bounded); err != nil && ctx.Err() == nil {
					log.Printf("search-rollout: hidden jobs: %v", err)
				}
				cancel()
			}
		}
	}()
	refresh := time.NewTicker(g.options.refresh)
	defer refresh.Stop()
	for {
		select {
		case <-ctx.Done():
			workers.Wait()
			bounded, cancel := context.WithTimeout(context.Background(), viewMaxAge)
			g.flush(bounded)
			cancel()
			return
		case <-refresh.C:
			if err := g.reload(ctx); err != nil && ctx.Err() == nil {
				log.Printf("search-rollout: state: %v", err)
			}
		}
	}
}

func (g *gateway) reload(ctx context.Context) error {
	g.reloading.Lock()
	defer g.reloading.Unlock()
	ctx, cancel := context.WithTimeout(ctx, viewMaxAge)
	defer cancel()
	state, err := rollout.Load(ctx, g.pool)
	if err != nil {
		return err
	}
	targets, err := rollout.Targets(ctx, g.pool)
	if err != nil {
		return err
	}
	next := &view{state: state, targets: targets, at: time.Now()}
	g.mu.Lock()
	if previous := g.view.Load(); previous != nil {
		// A heartbeat may have expired and recovered between status requests.
		g.trackFitness(previous)
		if previous.servingCandidate() != next.servingCandidate() {
			g.backlog = ""
		}
	}
	g.trackFitness(next)
	g.view.Store(next)
	same := state.Epoch == g.epoch && state.SteppedAt.Equal(g.stepped)
	g.mu.Unlock()
	if same {
		return nil
	}
	// Continue from the step's stored observations, so that a restarted gateway
	// keeps the evidence against the candidate.
	var stored []byte
	err = g.pool.QueryRow(ctx, "SELECT stats FROM searchdb_rollout WHERE singleton AND epoch=$1 AND stepped_at=$2",
		state.Epoch, state.SteppedAt).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the step moved again
	}
	var restored stats
	if err == nil {
		err = json.Unmarshal(stored, &restored)
	}
	if err != nil {
		return fmt.Errorf("observations: %w", err)
	}
	g.mu.Lock()
	g.epoch, g.stepped, g.stats, g.changed = state.Epoch, state.SteppedAt, restored, false
	g.mu.Unlock()
	g.failures.Store(0)
	g.writerFailures.Store(0)
	return nil
}

// current reports whether s is the step being observed; callers hold g.mu.
func (g *gateway) current(s step) bool { return s.epoch == g.epoch && s.stepped.Equal(g.stepped) }

func (g *gateway) observe(s step, change func(*stats)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current(s) {
		change(&g.stats)
		g.changed = true
	}
}

// count changes a consecutive-failure counter for a reply of the current step.
func (g *gateway) count(s step, change func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current(s) {
		change()
	}
}

func (g *gateway) flush(ctx context.Context) {
	g.flushing.Lock()
	defer g.flushing.Unlock()
	g.mu.Lock()
	if !g.changed {
		g.mu.Unlock()
		return
	}
	data, err := json.Marshal(g.stats)
	epoch, stepped := g.epoch, g.stepped
	g.changed = false
	g.mu.Unlock()
	if err == nil {
		_, err = g.pool.Exec(ctx, "UPDATE searchdb_rollout SET stats=$1 WHERE singleton AND epoch=$2 AND stepped_at=$3",
			data, epoch, stepped)
	}
	if err != nil {
		log.Printf("search-rollout: stats: %v", err)
		g.mu.Lock()
		if g.epoch == epoch && g.stepped.Equal(stepped) {
			g.changed = true
		}
		g.mu.Unlock()
	}
}

// withdraw takes the candidate out of reads: its share goes, and it cannot
// stand in for the writer either. The observations stay, so a larger share is
// refused until an operator resets the step. A proven release serving no share
// is left alone: a difference then points at the new writer.
func (g *gateway) withdraw(ctx context.Context, s step, reason string) {
	if v := g.view.Load(); v != nil && (v.state.Withdrawn || v.state.Share == 0 && v.state.CandidateProven) {
		return
	}
	log.Printf("search-rollout: withdrawing the candidate: %s", reason) //nolint:gosec // routed paths, engine ids and replies
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), viewMaxAge)
	defer cancel()
	// The evidence is durable before anyone can see the withdrawal.
	g.flush(ctx)
	if _, err := g.pool.Exec(ctx, "UPDATE searchdb_rollout SET share=0, withdrawn=true, note=$1 "+
		"WHERE singleton AND epoch=$2 AND stepped_at=$3 AND NOT withdrawn AND (share>0 OR NOT candidate_proven)",
		"withdrawn: "+reason, s.epoch, s.stepped); err != nil {
		log.Printf("search-rollout: withdraw: %v", err)
		return
	}
	if err := g.reload(ctx); err != nil {
		log.Printf("search-rollout: state: %v", err)
	}
}

// unfit explains why the candidate cannot answer reads of indexes, or is empty.
func (g *gateway) unfit(v *view, indexes []string) string {
	if time.Since(v.at) > viewMaxAge {
		return "rollout state is stale"
	}
	return unfit(v.state, v.targets, indexes, g.options.heartbeat)
}

func unfit(s rollout.State, targets map[string]rollout.Target, indexes []string, heartbeat time.Duration) string {
	switch {
	case !s.Active():
		return "no upgrade in progress"
	case s.Candidate == "":
		return "no candidate"
	}
	target, ok := targets[s.Candidate]
	if !ok || !target.Capture {
		return "candidate changes are not captured"
	}
	old := stale(target, targets[s.Writer])
	// A handoff pauses writes, so the standby cannot fall further behind, and
	// the next epoch's fence refuses its follower as expected. Reads of a hung
	// writer must still reach it; the lag bound applies as always.
	paused := s.Phase == rollout.Promoting
	for _, index := range indexes {
		switch index {
		case "jobs":
			switch {
			case !target.Built:
				return "candidate jobs are not built"
			case target.AttestedEpoch != s.Epoch:
				return "candidate has not attested its boundary in this epoch"
			case !paused && (target.HeartbeatAt == nil || time.Since(*target.HeartbeatAt) > heartbeat):
				return "candidate follower is not running"
			case !paused && target.Error != "":
				return "candidate follower: " + target.Error
			}
		case "companies", "suggestions":
			if slices.Contains(old, index) {
				return "candidate " + index + " are older than the writer's"
			}
		}
	}
	return ""
}

// stale names the whole-rebuild indexes of target that are older than the writer's.
func stale(target, writer rollout.Target) []string {
	var out []string
	older := func(name string, built, writers *time.Time) {
		if built == nil || writers != nil && built.Before(*writers) {
			out = append(out, name)
		}
	}
	older("companies", target.CompaniesBuiltAt, writer.CompaniesBuiltAt)
	older("suggestions", target.SuggestionsBuiltAt, writer.SuggestionsBuiltAt)
	return out
}

const candidateLag = `COALESCE((SELECT EXTRACT(EPOCH FROM clock_timestamp() - changed_at)
	FROM searchdb_dirty WHERE target=$1 ORDER BY changed_at LIMIT 1), 0)`

func (g *gateway) queueLimit(lag float64, excessRemovals bool) string {
	switch {
	case lag > g.options.maxLag.Seconds():
		return fmt.Sprintf("candidate lags %.0fs behind", lag)
	case excessRemovals:
		return "too many unapplied removals to exclude"
	}
	return ""
}

// pending reads the candidate's lag and the removals it has not applied, fresh
// for every read it is about to answer.
func (g *gateway) pending(ctx context.Context, release string) ([]int64, error) {
	var lag float64
	var removed []int64
	err := g.pool.QueryRow(ctx, `SELECT `+candidateLag+`,
		ARRAY(SELECT job_id FROM searchdb_dirty WHERE target=$1 AND removal ORDER BY job_id LIMIT $2)`,
		release, g.options.maxExclude+1).Scan(&lag, &removed)
	if err != nil {
		return nil, err
	}
	// A direct read can see a fallback and recovery between status requests.
	reason := g.queueLimit(lag, len(removed) > g.options.maxExclude)
	g.mu.Lock()
	if v := g.view.Load(); v != nil && v.servingCandidate() == release {
		g.backlog = reason
		g.trackFitness(v)
	}
	g.mu.Unlock()
	if reason != "" {
		return nil, errors.New(reason)
	}
	return removed, nil
}

// trackFitness counts transitions in either direction so recovery cannot revive
// a cached candidate answer. Callers hold g.mu and visit views in serving order.
func (g *gateway) trackFitness(v *view) string {
	reason := g.unfit(v, []string{"jobs"})
	if reason == "" {
		reason = g.backlog
	}
	if fit := reason == ""; fit != g.jobsFit {
		g.jobsFit = fit
		g.fitness++
	}
	return reason
}

// cacheState checks the same queue limits as pending without fetching IDs.
func (g *gateway) cacheState(ctx context.Context, candidate string) (hidden, backlog string, err error) {
	// Read now, not from the view: a cache keyed on an older sum could still
	// count a job that is hidden since. The sum only grows.
	const total = `SELECT (COALESCE((SELECT sum(revision) FROM searchdb_hidden), 0)
		+ COALESCE((SELECT revisions FROM searchdb_hidden_total), 0))::text`
	if candidate == "" {
		err = g.pool.QueryRow(ctx, total).Scan(&hidden)
		return hidden, "", err
	}
	var lag float64
	var excess bool
	err = g.pool.QueryRow(ctx, total+", "+candidateLag+`,
		EXISTS(SELECT 1 FROM searchdb_dirty WHERE target=$1 AND removal ORDER BY job_id OFFSET $2)`,
		candidate, g.options.maxExclude).Scan(&hidden, &lag, &excess)
	return hidden, g.queueLimit(lag, excess), err
}

// cacheGeneration pairs a route and its jobs fitness with the live queue check.
func (g *gateway) cacheGeneration(ctx context.Context) (*view, string, string) {
	for before := g.view.Load(); before != nil; before = g.view.Load() {
		candidate := before.servingCandidate()
		hidden, backlog, err := g.cacheState(ctx, candidate)
		if err != nil {
			break
		}
		g.mu.Lock()
		v := g.view.Load()
		if v == nil || v.state.Revision != before.state.Revision || v.servingCandidate() != candidate {
			g.mu.Unlock()
			continue // the queue belongs to a different route
		}
		g.backlog = backlog
		jobs := g.trackFitness(v)
		fitness := g.fitness
		g.mu.Unlock()
		// The process ID keeps the fitness counter unique across restarts.
		generation := fmt.Sprintf("%d.%d.%d.%s.%s.%d", v.state.Epoch, v.state.Share, v.state.Revision, hidden, g.id, fitness)
		return v, generation, jobs
	}
	return nil, "", ""
}

func (g *gateway) status(w http.ResponseWriter, r *http.Request) {
	query, cancel := context.WithTimeout(r.Context(), hiddenTimeout)
	defer cancel()
	v, generation, jobs := g.cacheGeneration(query)
	if v == nil {
		writeError(w, http.StatusServiceUnavailable, "internal", "rollout state is unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"state":      v.state,
		"targets":    v.targets,
		"generation": generation,
		"unfit": map[string]string{
			"jobs":        jobs,
			"companies":   g.unfit(v, []string{"companies"}),
			"suggestions": g.unfit(v, []string{"suggestions"}),
		},
	})
}
