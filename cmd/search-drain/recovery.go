package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// A revision describes a set of IDs. Rebuild each from Postgres, never from
// an old document that may now be private or physically deleted.
type drainPosition struct {
	Instance string `json:"instance"`
	Source   string `json:"source"`
	Seq      int64  `json:"seq"`
	After    int64  `json:"after"`
	Offset   int64  `json:"offset"`
	Guarded  bool   `json:"guarded"`
}

const positionPath = "/indexes/jobs/drain-position"

type drainRecovery struct {
	rollback              *rollbackWrites
	conn                  *pgx.Conn
	endpoint, key, source string
	start                 drainPosition
	next, offset          int64
	ackErr, auditErr      error
}

func adapterRequest(ctx context.Context, endpoint, key, method, path string, body, out any) error {
	var data io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		data = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(endpoint, "/")+path, data)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SearchDB %s %s returned %d", method, path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// The same connection owns the writer lock and every acknowledgement transaction.
// Losing it stops acknowledgements, even if a second worker has already taken over.
func beginRecovery(ctx context.Context, pool *pgxpool.Pool, endpoint, key string, stop func() bool) (*drainRecovery, error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, err
	}
	r := &drainRecovery{conn: conn, endpoint: endpoint, key: key}
	if err = r.prepare(ctx, pool, stop); err != nil {
		r.close()
		return nil, err
	}
	return r, nil
}

func (r *drainRecovery) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = r.conn.Close(ctx)
}

func (r *drainRecovery) prepare(ctx context.Context, pool *pgxpool.Pool, stop func() bool) error {
	var locked bool
	if err := r.conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended('freehire/searchdb-drain',0))").Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return errors.New("another SearchDB drain is running")
	}
	if err := adapterRequest(ctx, r.endpoint, r.key, "GET", positionPath, nil, &r.start); err != nil {
		return err
	}
	var high int64
	if err := r.conn.QueryRow(ctx, "SELECT source, high_water FROM searchdb_origin WHERE singleton").Scan(&r.source, &high); err != nil {
		return err
	}
	if r.start.Instance == "" || r.start.Seq < 0 || r.start.After < 0 || r.start.Offset < 0 || r.start.Seq > high ||
		(r.start.Source != "" && r.start.Source != r.source) || (r.start.Source == "" && r.start.Seq != 0) {
		return errors.New("SearchDB generation and Postgres history disagree")
	}
	// No new revisions can be acknowledged until the loop exits. A failed run
	// leaves the old cursor and any requeues already committed are idempotent.
	cursor := r.start.Seq
	queued := 0
	for cursor < high {
		if stop != nil && stop() {
			return errDrainPaused
		}
		var ids []int64
		var next int64
		err := r.conn.QueryRow(ctx, `
        SELECT array_agg(job_id), COALESCE(max(seq),0) FROM
         (SELECT job_id,seq FROM searchdb_acked WHERE seq>$1 AND seq<=$2 ORDER BY seq LIMIT 2000) page`, cursor, high).Scan(&ids, &next)
		if err != nil {
			return err
		}
		if len(ids) == 0 || next <= cursor {
			return errors.New("incomplete SearchDB recovery history")
		}
		if err = r.enqueue(ctx, ids, true); err != nil {
			return err
		}
		queued += len(ids)
		cursor = next
	}
	// A saved cursor may be halfway through an audit of a different snapshot.
	// While fenced, walk both sides from zero before the drain mutates offsets.
	after, offset := r.start.After, r.start.Offset
	if r.start.Guarded {
		after, offset = 0, 0
	}
	repairs := 0
	for {
		if stop != nil && stop() {
			return errDrainPaused
		}
		next, skip, ids, err := auditSearchDB(ctx, pool, r.endpoint, r.key, after, offset, 256)
		if err == nil {
			err = r.enqueue(ctx, ids, false)
		}
		if err != nil {
			// Continue normal removals, but keep the fence and retry on the next run.
			r.auditErr = fmt.Errorf("audit: %w", err)
			r.next, r.offset = r.start.After, r.start.Offset
			break
		}
		repairs += len(ids)
		if !r.start.Guarded || (next == 0 && skip == 0) {
			r.next, r.offset = next, skip
			break
		}
		// Stop each completed walk independently. Never persist these sentinels.
		after, offset = next, skip
		if after == 0 {
			after = -1
		}
		if offset == 0 {
			offset = -1
		}
	}
	log.Printf("SearchDB recovery: position=%d source_position=%d replay_ids=%d audit_after=%d repair_ids=%d", r.start.Seq, high, queued, r.next, repairs)
	return nil
}

var errDrainPaused = errors.New("drain paused")

func (r *drainRecovery) enqueue(ctx context.Context, ids []int64, replay bool) error {
	if len(ids) == 0 {
		return nil
	}
	// Keep all live leases. A confirmed rollback re-arms a previously failed
	// ID once. Audits never reset attempt counts. The removal path rechecks
	// visibility in case a job reopened during recovery.
	_, err := r.conn.Exec(ctx, `
    WITH active AS MATERIALIZED (
        SELECT id, COALESCE(posted_at,created_at) AS posted
        FROM jobs WHERE id=ANY($1::bigint[]) AND NOT is_private AND closed_at IS NULL AND duplicate_of IS NULL
    ), queued AS (
        INSERT INTO search_outbox(job_id,job_posted_at)
        SELECT id,posted FROM active ORDER BY id
        ON CONFLICT (job_id) DO UPDATE SET
            attempts=0, claimed_at=NULL, failed_at=NULL, last_error=''
        WHERE $2::boolean AND search_outbox.failed_at IS NOT NULL
    )
    INSERT INTO search_delete_outbox(job_id)
    SELECT unnest($1::bigint[]) EXCEPT SELECT id FROM active
    ON CONFLICT (job_id) DO UPDATE SET
        attempts=0, claimed_at=NULL, failed_at=NULL, last_error=''
    WHERE $2::boolean AND search_delete_outbox.failed_at IS NOT NULL`, ids, replay)
	return err
}

// Commit the record of IDs and the removal of the outbox rows together.
// This is called only after the engine has confirmed the batch. Keeping
// only the latest position per ID bounds storage by the number of jobs seen.
func (r *drainRecovery) complete(ctx context.Context, q *db.Queries, entries []searchdrain.Claimed, ack func(*db.Queries) error) error {
	if r == nil || len(entries) == 0 {
		return ack(q)
	}
	ids := make([]int64, len(entries))
	for i, e := range entries {
		ids[i] = e.JobID
	}
	err := pgx.BeginFunc(ctx, r.conn, func(tx pgx.Tx) error {
		// Lock only while acknowledging, never during an HTTP write. A crawler
		// updating this job now has to enqueue after the old claim is gone.
		// Take locks in a stable order and in the original 1000-entry chunks.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '5s'"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT id FROM jobs WHERE id=ANY($1::bigint[]) ORDER BY id FOR NO KEY UPDATE", ids); err != nil {
			return err
		}
		if err := ack(q.WithTx(tx)); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
        WITH head AS (
            UPDATE searchdb_origin SET high_water=high_water+cardinality($1::bigint[])
            WHERE singleton AND source=$2 RETURNING high_water
        )
        INSERT INTO searchdb_acked(job_id,seq)
        SELECT u.id, head.high_water-u.n+1
        FROM unnest($1::bigint[]) WITH ORDINALITY u(id,n) CROSS JOIN head
        ON CONFLICT(job_id) DO UPDATE SET seq=excluded.seq`, ids, r.source)
		if err == nil && tag.RowsAffected() != int64(len(ids)) {
			return errors.New("SearchDB recovery history disappeared")
		}
		return err
	})
	if err != nil {
		r.ackErr = err
	}
	return err
}

func (r *drainRecovery) finish(ctx context.Context) error {
	if r.ackErr != nil {
		return fmt.Errorf("outbox acknowledgement: %w", r.ackErr)
	}
	var seq int64
	if err := r.conn.QueryRow(ctx, "SELECT high_water FROM searchdb_origin WHERE singleton AND source=$1", r.source).Scan(&seq); err != nil {
		return err
	}
	// The generation token changes on every restart or promotion. Never mark a
	// different server current after a failover in the middle of a wave.
	// The cursor records durable handoff to Postgres queues. It is not a
	// readiness signal. A guarded restart waits even for leased or failed rows.
	ready := r.auditErr == nil && (r.rollback == nil || !r.rollback.failed)
	if ready && (r.start.Guarded || r.rollback != nil) {
		if err := r.conn.QueryRow(ctx, `
            SELECT NOT EXISTS (SELECT 1 FROM search_delete_outbox)
               AND NOT EXISTS (
                  SELECT 1 FROM search_outbox o JOIN jobs j ON j.id=o.job_id
                  WHERE NOT j.is_private AND j.closed_at IS NULL AND j.duplicate_of IS NULL
               )`).Scan(&ready); err != nil {
			return err
		}
		if !ready {
			log.Print("SearchDB remains fenced while the outbox has pending work")
		}
	}
	update := map[string]any{"from": r.start, "ready": ready, "source": r.source, "seq": seq, "after": r.next, "offset": r.offset}
	var saved drainPosition
	if err := adapterRequest(ctx, r.endpoint, r.key, "PUT", positionPath, update, &saved); err != nil {
		return err
	}
	if saved != (drainPosition{Instance: r.start.Instance, Source: r.source, Seq: seq, After: r.next, Offset: r.offset, Guarded: r.start.Guarded && !ready}) {
		return errors.New("wrong SearchDB recovery receipt")
	}
	return r.auditErr
}
