package search

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/meilisearch/meilisearch-go"
)

// ErrBadQuery marks a request Meilisearch rejected as malformed (400, e.g. an unparseable
// filter value from client input). A client mistake, not an engine fault: handlers map it
// to 400 without reporting it (see handler.classify). Match with errors.Is.
var ErrBadQuery = errors.New("bad query")

// ErrBusy marks a query Meilisearch turned away because its search queue was full (503,
// "Too many search requests running at the same time") or timed it out in that queue (408,
// with an empty body): the engine is overloaded or briefly stalled, e.g. while an index
// compaction or the last batches of a full rebuild finish. Handlers answer 503 with
// Retry-After and do not report it as a fault (see handler.classify). Match with errors.Is.
var ErrBusy = errors.New("search engine busy")

// ErrUnreachable marks a query the engine never answered: it is down, or the connection broke.
// Handlers answer 503 with Retry-After, as for ErrBusy, so a proxy can ask another copy of the
// API and a crawler comes back later, but still report it as a fault. Match with errors.Is.
var ErrUnreachable = errors.New("search engine unreachable")

// BusyRetryAfter is how long Meilisearch asks a turned-away caller to wait.
const BusyRetryAfter = 10 * time.Second

func isBusy(err error) bool {
	var me *meilisearch.Error
	return errors.As(err, &me) &&
		(me.StatusCode == http.StatusServiceUnavailable || me.StatusCode == http.StatusRequestTimeout)
}

// IsUnavailable reports whether err says the engine could not be reached or could not answer
// (connection refused, a timeout, exhausted retries, a 502/503/504 from a proxy or an
// overloaded engine, or a 408 for a request cut short) rather than that it rejected the
// request. Such a failure is not the fault of the documents in the call, so a queue worker
// must not charge them an attempt for it. A per-document rejection ("task N failed", any
// other 4xx) is not unavailability.
func IsUnavailable(err error) bool {
	var me *meilisearch.Error
	if !errors.As(err, &me) {
		// The SDK does not wrap the error of a reply cut short, whose status is lost.
		var broken *net.OpError
		return errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &broken)
	}
	if me.ErrCode == meilisearch.CommunicationError || me.ErrCode == meilisearch.TimeoutError ||
		me.ErrCode == meilisearch.MaxRetriesExceeded {
		return true
	}
	switch me.StatusCode {
	case http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// isBadRequest reports whether err is a Meilisearch API rejection with a 400
// status — the engine refusing a malformed query or filter — as opposed to a
// transport/engine failure. Such rejections are caused by the request itself.
func isBadRequest(err error) bool {
	var me *meilisearch.Error
	return errors.As(err, &me) && me.StatusCode == http.StatusBadRequest
}

// queryErr is engineErr for a query built from a client's input: a 400 is tagged ErrBadQuery.
// A free function because disjunctiveFacetCounts is one and has no client in scope.
func queryErr(ctx context.Context, op string, err error) error {
	if ctx.Err() == nil && isBadRequest(err) {
		return fmt.Errorf("%s: %w: %w", op, ErrBadQuery, err)
	}
	return engineErr(ctx, op, err)
}

// engineErr reports a failed engine call under the caller's op prefix. Cancellation and
// deadlines take priority over engine errors so a disconnected client does not read as a
// fault. An engine that is overloaded or stalled (503, 408) is tagged ErrBusy and one that did
// not answer at all ErrUnreachable. Anything else, a 400 included, stays an untagged fault.
func engineErr(ctx context.Context, op string, err error) error {
	ctxErr := ctx.Err()
	switch {
	case ctxErr != nil:
		return fmt.Errorf("%s: %w", op, ctxErr)
	case isBusy(err):
		return fmt.Errorf("%s: %w: %w", op, ErrBusy, err)
	case IsUnavailable(err):
		return fmt.Errorf("%s: %w: %w", op, ErrUnreachable, err)
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
}
