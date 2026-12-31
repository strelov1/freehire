package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// A job turned private or hard-deleted (searchdb_hidden) shows in no jobs read
// until every release that can answer has dropped it, and no write brings it
// back unnoticed. Every full write is recorded in searchdb_writes before it is
// sent and forgotten once the engine answers. One left behind, by a lost answer
// or a gateway that stopped, is fenced off: an engine that took a higher token
// has applied it or never will.

const (
	// The most hidden jobs one read can exclude: the engine's filter takes
	// 100,000 IDs, the caller's own included.
	maxHidden     = 50_000
	hiddenTimeout = 500 * time.Millisecond
)

var errHidden = errors.New("the hidden jobs are unknown")

// hidden lists the jobs no jobs read may show. Every read asks anew: a list kept
// from an earlier one can miss a job hidden since, so without an answer from
// PostgreSQL the read fails.
func (g *gateway) hidden(ctx context.Context) ([]int64, error) {
	query, cancel := context.WithTimeout(ctx, hiddenTimeout)
	defer cancel()
	var ids []int64
	err := g.pool.QueryRow(query, "SELECT ARRAY(SELECT job_id FROM searchdb_hidden WHERE NOT applied ORDER BY job_id LIMIT $1)",
		maxHidden+1).Scan(&ids)
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: %w", errHidden, err)
	case len(ids) > maxHidden:
		return nil, fmt.Errorf("%w: more than %d to exclude", errHidden, maxHidden)
	}
	return ids, nil
}

// unhidden runs a jobs read over while writes hide jobs behind it. A read takes
// the hidden list first and asks an engine after, so a write in between can put
// back a job the list no longer had. Every write of a hidden job passes this
// process, which counts it before sending it.
func (g *gateway) unhidden(jobs bool, read func() error) error {
	for range 3 {
		seen := g.rehidden.Load()
		if err := read(); err != nil || !jobs || g.rehidden.Load() == seen {
			return err
		}
	}
	return fmt.Errorf("%w: writes kept hiding jobs while the read ran", errHidden)
}

// jobsIndex reports that index holds jobs documents: the live one, or the one
// a rebuild fills and swaps out.
func jobsIndex(index any) bool { return index == "jobs" || index == "jobs_rebuild" }

// readsJobs reports that a read may return jobs documents. The drain's audit
// reads a route of its own, which returns no content.
func readsJobs(method, path string, body []byte) bool {
	if method != http.MethodPost {
		return false
	}
	if path == "/multi-search" {
		return slices.ContainsFunc(queries(body), func(q map[string]any) bool { return jobsIndex(q["indexUid"]) })
	}
	rest, ok := strings.CutPrefix(path, "/indexes/")
	index, action, _ := strings.Cut(rest, "/")
	return ok && jobsIndex(index) && (action == "search" || action == "documents/fetch")
}

// answers reports that release may answer jobs reads: hidden jobs are confirmed
// against the writer and the built candidate only. A candidate before that may
// hold documents of an earlier use.
func (g *gateway) answers(ctx context.Context, release string) (bool, error) {
	among := func(state rollout.State, targets map[string]rollout.Target) bool {
		return release == state.Writer || release == state.Candidate && targets[release].Built
	}
	if v := g.view.Load(); v != nil && among(v.state, v.targets) {
		return true, nil
	}
	// The view can lag a prepare or a build.
	state, err := rollout.Load(ctx, g.pool)
	if err != nil {
		return false, err
	}
	targets, err := rollout.Targets(ctx, g.pool)
	return err == nil && among(state, targets), err
}

// confirmHidden stops excluding a hidden job once nothing queued or on its way
// can add it again and no release that may answer holds it any longer, in the
// live index or in one being rebuilt, or once it is public again. Its removal is
// never given up: queued for a job still in a live index, and retried if the
// drain had stopped trying. A rebuild index loses it only when it is swapped in
// and the removal follows.
func (g *gateway) confirmHidden(ctx context.Context) error {
	// A write that waited for a job to turn public can have hidden it after. The
	// revision keeps a privatisation that commits meanwhile.
	if _, err := g.pool.Exec(ctx, `WITH shown AS (SELECT h.job_id, h.revision FROM searchdb_hidden h
			JOIN jobs j ON j.id = h.job_id WHERE NOT h.applied AND NOT j.is_private)
		UPDATE searchdb_hidden h SET applied = true, revision = nextval('searchdb_revision')
		FROM shown s WHERE h.job_id = s.job_id AND h.revision = s.revision`); err != nil {
		return err
	}
	if err := g.fold(ctx); err != nil {
		return err
	}
	v := g.view.Load()
	if v == nil {
		return nil
	}
	// Even while a mark keeps the job from being confirmed.
	rearmed, err := g.pool.Exec(ctx, `UPDATE search_delete_outbox o SET attempts = 0, claimed_at = NULL, failed_at = NULL
		FROM searchdb_hidden h WHERE h.job_id = o.job_id AND NOT h.applied AND o.failed_at IS NOT NULL`)
	if err != nil {
		return err
	}
	if n := rearmed.RowsAffected(); n > 0 {
		log.Printf("search-rollout: retrying %d removals of hidden jobs the drain had given up on", n) //nolint:gosec // a count
	}
	rows, err := g.pool.Query(ctx, `SELECT job_id, revision FROM searchdb_hidden h WHERE NOT applied
		AND NOT EXISTS (SELECT 1 FROM search_delete_outbox o WHERE o.job_id = h.job_id AND o.failed_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM searchdb_dirty d WHERE d.job_id = h.job_id)
		AND h.job_id NOT IN (SELECT unnest(job_ids) FROM searchdb_writes)
		ORDER BY job_id LIMIT 1000`)
	if err != nil {
		return err
	}
	revisions := map[int64]int64{}
	var ids []int64
	var id, revision int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &revision}, func() error {
		ids, revisions[id] = append(ids, id), revision
		return nil
	}); err != nil || len(ids) == 0 {
		return err
	}
	releases := []string{v.state.Writer}
	if v.state.Candidate != "" {
		releases = append(releases, v.state.Candidate)
	}
	live, rebuilding := map[int64]bool{}, map[int64]bool{}
	for _, release := range releases {
		for index, held := range map[string]map[int64]bool{"jobs": live, "jobs_rebuild": rebuilding} {
			found, err := g.holds(ctx, release, index, ids)
			if err != nil {
				return fmt.Errorf("%s: %s: %w", release, index, err)
			}
			for _, id := range found {
				held[id] = true
			}
		}
	}
	var gone, goneRevisions, still []int64
	for _, id := range ids {
		switch {
		case live[id]:
			still = append(still, id)
		case !rebuilding[id]:
			gone, goneRevisions = append(gone, id), append(goneRevisions, revisions[id])
		}
	}
	// A write recorded since the look above has moved the revision.
	if len(gone) > 0 {
		if _, err := g.pool.Exec(ctx, `UPDATE searchdb_hidden h SET applied = true
			FROM unnest($1::bigint[], $2::bigint[]) AS u(job_id, revision)
			WHERE h.job_id = u.job_id AND h.revision = u.revision`, gone, goneRevisions); err != nil {
			return err
		}
	}
	if len(still) > 0 {
		log.Printf("search-rollout: %d hidden jobs are still indexed; queueing their removal", len(still))
		_, err = g.pool.Exec(ctx, `INSERT INTO search_delete_outbox (job_id) SELECT unnest($1::bigint[])
			ON CONFLICT (job_id) DO NOTHING`, still)
	}
	return err
}

// fold keeps searchdb_hidden the size of what is pending: the revision of a
// confirmed row moves into the total in the same statement, so the cache
// generation never goes back.
func (g *gateway) fold(ctx context.Context) error {
	_, err := g.pool.Exec(ctx, `WITH gone AS (DELETE FROM searchdb_hidden WHERE applied RETURNING revision)
		UPDATE searchdb_hidden_total SET revisions = revisions + (SELECT sum(revision) FROM gone)
		WHERE singleton AND EXISTS (SELECT 1 FROM gone)`)
	if err != nil {
		return fmt.Errorf("fold confirmed jobs: %w", err)
	}
	return nil
}

// holds asks a release which of ids its index still contains.
func (g *gateway) holds(ctx context.Context, release, index string, ids []int64) ([]int64, error) {
	body, err := json.Marshal(map[string]any{"ids": ids, "fields": []string{"id"}, "limit": len(ids)})
	if err != nil {
		return nil, err
	}
	r, err := g.call(ctx, release, http.MethodPost, "/indexes/"+index+"/documents/fetch", "",
		http.Header{"Content-Type": {"application/json"}}, body)
	switch {
	case err != nil:
		return nil, err
	case r.status == http.StatusNotFound:
		return nil, nil // no such index
	case !r.ok():
		return nil, fmt.Errorf("status %d", r.status)
	}
	var found struct {
		Results []struct {
			ID int64 `json:"id"`
		} `json:"results"`
	}
	if err := json.Unmarshal(r.body, &found); err != nil {
		return nil, err
	}
	out := make([]int64, len(found.Results))
	for i, job := range found.Results {
		out[i] = job.ID
	}
	return out, nil
}

// excludeUnpublished hides again the jobs of the full writes in sent that are
// not public: a producer can have read them before they were hidden or deleted.
// The new revision makes a confirmation that looked earlier fail. A deletion of
// a closed job or a repost marks nothing unless it can see such a write, so one
// under way is waited out. A batch holds tens of thousands of IDs, so the sets
// are subtracted rather than joined: a join of them is planned as a nested loop.
const excludeUnpublished = `, written AS (SELECT DISTINCT unnest(job_ids) AS id FROM sent),
	marked AS MATERIALIZED (SELECT j.id FROM jobs j WHERE j.id = ANY (ARRAY(SELECT id FROM written))
		AND NOT j.is_private AND (j.closed_at IS NOT NULL OR j.duplicate_of IS NOT NULL)
		ORDER BY j.id FOR KEY SHARE OF j)
	INSERT INTO searchdb_hidden AS h (job_id, revision)
	SELECT u.id, nextval('searchdb_revision') FROM (
		SELECT id FROM written
		EXCEPT SELECT j.id FROM jobs j WHERE j.id = ANY (ARRAY(SELECT id FROM written))
			AND NOT j.is_private AND j.closed_at IS NULL AND j.duplicate_of IS NULL
		EXCEPT SELECT id FROM marked) u
	ORDER BY u.id
	ON CONFLICT (job_id) DO UPDATE SET applied = false, revision = nextval('searchdb_revision')`

// requeued stamps a queue entry anew: a claim may be acknowledged for what was
// there before the write, and a dead letter would stay one.
const requeued = ` ON CONFLICT (job_id) DO UPDATE SET id = DEFAULT, created_at = now(), attempts = 0,
	claimed_at = NULL, failed_at = NULL, last_error = ''`

// removeUnlisted queues the removal, or the closed marker, of the written
// subjects that search no longer lists: the write can have put them back.
const removeUnlisted = `removal AS (INSERT INTO search_delete_outbox (job_id)
	SELECT s.id FROM subjects s WHERE NOT EXISTS (SELECT 1 FROM jobs j WHERE j.id = s.id
		AND j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private)
	ORDER BY s.id` + requeued + `)`

// rehide runs statement, which ends with excludeUnpublished, and tells the reads
// under way when it hid a job.
func (g *gateway) rehide(ctx context.Context, q rollout.Querier, statement string, args ...any) error {
	tag, err := q.Exec(ctx, statement+excludeUnpublished, args...)
	if err == nil && tag.RowsAffected() > 0 {
		g.rehidden.Add(1)
	}
	return err
}

// begin numbers a write this process has on its way, so that fenceOff leaves its
// record alone until finished.
func (g *gateway) begin() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sent++
	g.inflight[g.sent] = true
	return g.sent
}

func (g *gateway) finished(n int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.inflight, n)
}

// record makes a full write durable before it is sent with token, hiding any job
// it names that is not public.
func (g *gateway) record(ctx context.Context, q rollout.Querier, n int64, release string, token uint64, ids []int64) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := g.rehide(ctx, q, `WITH sent AS (
			INSERT INTO searchdb_writes (gateway, n, release, token, job_ids) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (gateway, n) DO UPDATE SET token = excluded.token RETURNING job_ids)
		`, g.id, n, release, int64(token), ids); err != nil { //nolint:gosec // the epoch stays far below 2^31
		return fmt.Errorf("record a write: %w", err)
	}
	return nil
}

// settle forgets an answered write. What it may have put back, because the job
// closed or stopped being public meanwhile, is queued for removal and hidden
// again if it is not public.
func (g *gateway) settle(ctx context.Context, q rollout.Querier, n int64, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	if err := g.rehide(ctx, q, `WITH sent AS (DELETE FROM searchdb_writes WHERE gateway = $1 AND n = $2 RETURNING job_ids),
		subjects AS (SELECT DISTINCT unnest(job_ids) AS id FROM sent),
		`+removeUnlisted, g.id, n); err != nil {
		return fmt.Errorf("settle a write: %w", err)
	}
	return nil
}

// lostWrite is a recorded write nobody waits for any more.
type lostWrite struct {
	gateway  string
	n, token int64
	release  string
}

// unsettled keeps an answered write whose record could not be dropped.
func (g *gateway) unsettled(n int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answered[n] = true
}

// settleAnswered retries those records: their outcome is known, and before a
// prepare nothing else resolves them. No reply waits on it, so it has the time
// a large batch needs.
func (g *gateway) settleAnswered(ctx context.Context) {
	g.mu.Lock()
	numbers := slices.Collect(maps.Keys(g.answered))
	g.mu.Unlock()
	for _, n := range numbers {
		if ctx.Err() != nil {
			return // settle has its own timeout. Leave the rest for recovery.
		}
		if err := g.settle(ctx, g.pool, n, recordTimeout); err != nil {
			log.Printf("search-rollout: %v", err)
			continue
		}
		g.mu.Lock()
		delete(g.answered, n)
		g.mu.Unlock()
	}
}

// claimBarrier reports that no barrier of release is running, and takes it.
func (g *gateway) claimBarrier(release string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fencing[release] {
		return false
	}
	g.fencing[release] = true
	return true
}

func (g *gateway) releaseBarrier(release string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.fencing, release)
}

// fenceOff resolves the writes whose outcome is unknown. A barrier runs on its
// own, one per release: an engine that hangs holds up only its own writes.
func (g *gateway) fenceOff(ctx context.Context, barriers *sync.WaitGroup) error {
	g.settleAnswered(ctx)
	// One snapshot of the route and the writes: a detach between two reads would
	// give writes from before it a token from after it, which fences the engine again.
	var state rollout.State
	var recorded []lostWrite
	snapshot := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if err := pgx.BeginTxFunc(ctx, g.pool, snapshot, func(tx pgx.Tx) (err error) {
		if state, err = rollout.Load(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT gateway, n, release, token FROM searchdb_writes")
		if err != nil {
			return err
		}
		var w lostWrite
		_, err = pgx.ForEachRow(rows, []any{&w.gateway, &w.n, &w.release, &w.token}, func() error {
			recorded = append(recorded, w)
			return nil
		})
		return err
	}); err != nil {
		return err
	}
	lost := map[string][]lostWrite{}
	g.mu.Lock()
	for _, w := range recorded {
		if w.gateway != g.id || !g.inflight[w.n] && !g.answered[w.n] {
			lost[w.release] = append(lost[w.release], w)
		}
	}
	g.mu.Unlock()
	var failed []error
	for release, writes := range lost {
		_, known := g.engines[release]
		switch {
		case !known || release != state.Writer && release != state.Candidate:
			// Nothing reads it, and only a prepare brings it back, which fences
			// it past these writes.
			if err := g.resolve(ctx, writes); err != nil {
				failed = append(failed, err)
			}
		case !state.Fenced:
			// Producers may still write around the gateway, and a fence would
			// refuse them. prepare fences the writer.
		case g.claimBarrier(release):
			barriers.Add(1)
			go func(state rollout.State) {
				defer barriers.Done()
				defer g.releaseBarrier(release)
				if err := g.fenceRelease(ctx, state, release, writes); err != nil && ctx.Err() == nil {
					log.Printf("search-rollout: %v", err)
				}
			}(state)
		}
	}
	return errors.Join(failed...)
}

// fenceRelease fences release past writes and resolves them.
func (g *gateway) fenceRelease(ctx context.Context, state rollout.State, release string, writes []lostWrite) error {
	if err := g.barrier(ctx, &state, release, writes); err != nil {
		return fmt.Errorf("fence off %d writes to %s: %w", len(writes), release, err)
	}
	log.Printf("search-rollout: fenced off %d writes to %s with an unknown outcome", len(writes), release)
	return g.resolve(ctx, writes)
}

// barrier raises release's fence past the tokens of writes. The engine answers
// once every write it had admitted has finished, and refuses the others since.
func (g *gateway) barrier(ctx context.Context, state *rollout.State, release string, writes []lostWrite) error {
	var top uint64
	for _, w := range writes {
		top = max(top, uint64(w.token)) //nolint:gosec // recorded from a uint64 token below 2^63
	}
	// The engine answers once every write it admitted has finished, and a caller
	// that gives up first leaves a thread of it waiting on the fence: wait as
	// long as a write may run.
	ctx, cancel := context.WithTimeout(ctx, catalogueTimeout)
	defer cancel()
	engine := g.engines[release]
	engine.Client = &http.Client{Transport: engine.Client.Transport}
	var token uint64
	if release == state.Writer {
		if top >= rollout.WriterToken(state.Epoch, state.WriteGeneration) {
			// Writes admitted from now on carry the next generation.
			if err := g.pool.QueryRow(ctx, `UPDATE searchdb_rollout SET write_generation = write_generation + 1
				WHERE singleton AND epoch=$1 AND write_generation=$2 RETURNING write_generation`,
				state.Epoch, state.WriteGeneration).Scan(&state.WriteGeneration); err != nil {
				return err
			}
		}
		token = rollout.WriterToken(state.Epoch, state.WriteGeneration)
	} else {
		// A standby: its follower's tokens are higher than those of earlier epochs.
		// An engine that does not even answer this is asked again in a moment.
		bounded, cancel := context.WithTimeout(ctx, capsTimeout)
		caps, err := engine.Capabilities(bounded)
		cancel()
		if err != nil {
			return err
		}
		token = max(caps.Fence, rollout.EpochToken(state.Epoch))
	}
	if top >= token {
		return fmt.Errorf("token %d is not past the writes' %d", token, top)
	}
	return engine.Fence(ctx, token)
}

// resolve forgets fenced-off writes, hiding again what they may have added. The
// writer's drain then brings their documents back to what PostgreSQL says now,
// whatever a late write left in them: listed jobs are written again, the others
// removed.
func (g *gateway) resolve(ctx context.Context, writes []lostWrite) error {
	gateways, numbers, tokens := make([]string, len(writes)), make([]int64, len(writes)), make([]int64, len(writes))
	for i, w := range writes {
		gateways[i], numbers[i], tokens[i] = w.gateway, w.n, w.token
	}
	// A write sent again since carries another token and stays.
	if err := g.rehide(ctx, g.pool, `WITH sent AS (
			DELETE FROM searchdb_writes w USING unnest($1::text[], $2::bigint[], $3::bigint[]) AS u(gateway, n, token)
			WHERE w.gateway = u.gateway AND w.n = u.n AND w.token = u.token RETURNING w.job_ids),
		subjects AS (SELECT DISTINCT unnest(job_ids) AS id FROM sent),
		rewrite AS (INSERT INTO search_outbox (job_id, job_posted_at)
			SELECT j.id, COALESCE(j.posted_at, j.created_at) FROM subjects s JOIN jobs j ON j.id = s.id
			WHERE j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private
			ORDER BY j.id`+requeued+`),
		`+removeUnlisted, gateways, numbers, tokens); err != nil {
		return fmt.Errorf("settle fenced writes: %w", err)
	}
	return nil
}
