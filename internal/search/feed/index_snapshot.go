package feed

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var indexRefreshFailures = promauto.NewCounter(prometheus.CounterOpts{
	Name: "freehire_me_feed_index_refresh_failures_total",
	Help: "Failed background reads of the match feed index cutoff.",
})

const (
	indexRefreshInterval = time.Minute
	indexRefreshTimeout  = 8 * time.Second
	// SearchDrainHighWater looks for pending jobs created in the last 24 hours.
	indexLookback = 24 * time.Hour
)

type indexQueue interface {
	SearchDrainHighWater(context.Context) (pgtype.Timestamptz, error)
}

type indexSample struct {
	checkedAt time.Time
	cutoff    int64
}

// IndexSnapshot keeps the slow, account-independent queue read off the feed request path.
type IndexSnapshot struct {
	queue   indexQueue
	latest  atomic.Pointer[indexSample]
	refresh chan struct{}
}

func NewIndexSnapshot(queue indexQueue) *IndexSnapshot {
	return &IndexSnapshot{queue: queue, refresh: make(chan struct{}, 1)}
}

// At is the inclusive cutoff in Unix seconds for a new feed session.
func (s *IndexSnapshot) At(now time.Time) int64 {
	var sample *indexSample
	if s != nil {
		sample = s.latest.Load()
		if sample == nil || now.Sub(sample.checkedAt) >= indexRefreshInterval {
			select {
			case s.refresh <- struct{}{}:
			default:
			}
		}
	}
	// The pending-job window itself provides a safe bound before any successful query.
	safe := now.Add(-indexLookback).Unix() - 1
	if sample == nil {
		return safe
	}
	return max(safe, min(sample.cutoff, now.Unix()-1))
}

// Run warms the snapshot at startup, then refreshes on demand at most once a minute.
func (s *IndexSnapshot) Run(ctx context.Context) {
	ticker := time.NewTicker(indexRefreshInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.sample(ctx, time.Now())
		ticker.Reset(indexRefreshInterval)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		select {
		case <-ctx.Done():
			return
		case <-s.refresh:
		}
	}
}

func (s *IndexSnapshot) sample(ctx context.Context, now time.Time) {
	readCtx, cancel := context.WithTimeout(ctx, indexRefreshTimeout)
	defer cancel()
	pending, err := s.queue.SearchDrainHighWater(readCtx)
	if err != nil {
		if ctx.Err() == nil {
			indexRefreshFailures.Inc()
			slog.Warn("matches: refresh index snapshot", "error", err)
		}
		return
	}
	cutoff := now.Unix() - 1
	if pending.Valid {
		cutoff = min(cutoff, pending.Time.Unix()-1)
	}
	s.latest.Store(&indexSample{checkedAt: now, cutoff: cutoff})
}
