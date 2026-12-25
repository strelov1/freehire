package main

import (
	"context"
	"fmt"
	"log"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/ingest/atsboard"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/externalid"
)

// closeRelaysOfClosedTwins closes an unsignalled posting whose stored URL is another source's
// vacancy once that source's own row for it has been closed on evidence. A Telegram post
// linking to an Ashby or Lever page has no close signal of its own (no crawl re-visits it,
// its page is an SPA shell), while the employer's board crawl closes the native row correctly;
// this links the two by the native row's dedup key rather than leaving the relay to the age rule.
//
// The URL is resolved to (source, external id) OFFLINE, through the one recognizer every
// other URL-to-board path uses (atsboard.Recognize) and the id table that reads the id where
// each adapter stores it (atsboard.PostingID). A URL naming no stored identity is skipped: a
// Recruitee posting's URL carries only a slug, while its stored id is the offer number.
//
// Two statements in one transaction, each twin a point lookup on (source, external_id). The
// spec carries the url the identity was resolved from, and the lock statement rechecks it
// against the row's current url: a concurrent re-extraction of the post may have rewritten it.
func closeRelaysOfClosedTwins(ctx context.Context, pool *pgxpool.Pool, queries *db.Queries, sources []string) error {
	rows, err := queries.SelectOpenUnsignalledPostings(ctx, sources)
	if err != nil {
		return fmt.Errorf("select relay postings: %w", err)
	}
	specs := make([]string, 0, len(rows))
	for _, r := range rows {
		if twin := twinIdentity(r.URL); twin != "" {
			specs = append(specs, strconv.FormatInt(r.ID, 10)+"|"+twin+"|"+r.URL)
		}
	}
	if len(specs) == 0 {
		return nil
	}
	closed, err := closeLockedRelays(ctx, pool, queries, specs)
	if err != nil {
		return err
	}
	log.Printf("liveness: closed %d of %d relayed postings with a resolvable native twin", closed, len(specs))
	return nil
}

// closeLockedRelays is the twin close as one transaction: the relay's jobs row is locked
// first and its activity row second (the global lock order), which needs two statements —
// a single statement row-marking both tables lets the planner pick the order.
func closeLockedRelays(ctx context.Context, pool *pgxpool.Pool, queries *db.Queries, specs []string) (closed int64, err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := queries.WithTx(tx)
	locked, err := q.LockRelayedPostingsOfClosedTwin(ctx, specs)
	if err != nil {
		return 0, err
	}
	if len(locked) > 0 {
		args := db.CloseRelayedPostingsOfClosedTwinParams{
			RelayIds: make([]int64, 0, len(locked)),
			TwinIds:  make([]int64, 0, len(locked)),
		}
		for _, pair := range locked {
			args.RelayIds = append(args.RelayIds, pair.RelayID)
			args.TwinIds = append(args.TwinIds, pair.TwinID)
		}
		closed, err = q.CloseRelayedPostingsOfClosedTwin(ctx, args)
		if err != nil {
			return 0, err
		}
	}
	return closed, tx.Commit(ctx)
}

// twinIdentity resolves a relay's URL to "<source>|<external id>", the native row's dedup key
// exactly as the ingest pipeline stores it (externalid.Namespace), or "".
//
// A URL of a single-company boardless source (Google Careers) has no board for Recognize to
// find; atsboard.BoardlessPostingID resolves it to the id under the empty namespace.
func twinIdentity(rawURL string) string {
	source, board, _, ok := atsboard.Recognize(rawURL)
	if !ok {
		if source, id := atsboard.BoardlessPostingID(rawURL); id != "" {
			return source + "|" + externalid.Namespace("", id)
		}
		return ""
	}
	id := atsboard.PostingID(source, rawURL)
	if id == "" {
		return ""
	}
	return source + "|" + externalid.Namespace(board, id)
}
