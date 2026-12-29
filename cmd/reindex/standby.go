package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// FREEHIRE_SEARCHDB_STANDBY=1 builds the standby release of a blue-green SearchDB
// upgrade. MEILI_URL is the gateway's /r/<release> route. The writer keeps its
// queues and its drain keeps running, so this run publishes the index itself and
// the standby's follower applies what changed since the upgrade began.

// standbyBuild reports whether this run builds a standby release, and refuses
// one that could not. It goes to the standby's route only: on the writer it
// would go live without what the drain acknowledged meanwhile.
func standbyBuild(endpoint string, partial bool) (bool, error) {
	if os.Getenv("FREEHIRE_SEARCHDB_STANDBY") != "1" {
		return false, nil
	}
	if !search.SearchDBEnabled() || partial {
		return false, errors.New("FREEHIRE_SEARCHDB_STANDBY needs FREEHIRE_SEARCHDB=1 and a full rebuild")
	}
	u, err := url.Parse(endpoint)
	if err != nil || !strings.HasPrefix(u.Path, "/r/") {
		return false, errors.New("FREEHIRE_SEARCHDB_STANDBY builds through the gateway: set MEILI_URL to its /r/<release> route")
	}
	return true, nil
}

// standbyRecorded fails a build the gateway did not record. The engine serves
// the index, which reads as success, but the follower would wait for the record.
func standbyRecorded(ctx context.Context, q rollout.Querier, endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	release, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/r/"), "/")
	targets, err := rollout.Targets(ctx, q)
	if err != nil {
		return fmt.Errorf("read the standby's record: %w", err)
	}
	if !targets[release].Built {
		return fmt.Errorf("release %q serves the new jobs index, but the gateway did not record the build (its log says why): repeat it", release)
	}
	return nil
}

// standbyAsOf, set for a standby build, is when age and withholding are judged
// (writerAsOf); zero means now.
var standbyAsOf time.Time

// writerAsOf is the time the writer's documents reflect for age and
// withholding: its queues hold what changed with time up to the last
// time-crossings pass, and nothing later.
func writerAsOf(ctx context.Context, q timeCrossingsStore) (time.Time, error) {
	stored, err := q.GetMarkerPassCursor(ctx, timeCrossingsPass)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && stored == "" {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339Nano, stored)
}

// recordExpiry notes, in a blue-green setup, when the writer's freshness expiry
// ran, so that the standby's follower repeats it.
func recordExpiry(q timeCrossingsStore, expire func(context.Context) error) func(context.Context) error {
	if os.Getenv("FREEHIRE_SEARCHDB_RELEASE") == "" {
		return expire
	}
	return func(ctx context.Context) error {
		at := time.Now()
		if err := expire(ctx); err != nil {
			return err
		}
		return q.SetMarkerPassCursor(ctx, db.SetMarkerPassCursorParams{
			Pass: search.FreshExpiryPass, AfterCompany: at.UTC().Format(time.RFC3339Nano),
		})
	}
}

// publishTries and publishPause outlast a follower round that started before the
// build: saving the live index's position makes the engine refuse a publication.
const publishTries = 15

var publishPause = 2 * time.Second

// publishStandby puts the standby's rebuilt index, standing at saved, live.
func publishStandby(ctx context.Context, endpoint, key string, saved search.JobsPosition) error {
	for try := 1; ; try++ {
		_, publishErr := search.PublishRebuiltJobs(ctx, endpoint, key, saved)
		if publishErr == nil {
			return nil
		}
		if try < publishTries {
			log.Printf("reindex: publish the standby index, trying again: %v", publishErr)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(publishPause):
			}
		}
		now, err := search.ReadJobsPosition(ctx, endpoint, key, search.RebuiltJobs)
		if errors.Is(err, search.ErrNoIndex) {
			// Publication keeps the candidate's instance. If the reply was
			// lost, the follower may already have advanced its checkpoint.
			live, err := search.ReadJobsPosition(ctx, endpoint, key, search.LiveJobs)
			if err != nil {
				return fmt.Errorf("read the live index: %w", err)
			}
			if live.Instance != "" && live.Instance == saved.Instance && live.Source != "" &&
				live.Source == saved.Source && live.Seq >= saved.Seq && !live.Guarded {
				return nil
			}
			return publishErr
		}
		if try == publishTries {
			return publishErr
		}
		if err != nil {
			return fmt.Errorf("read the rebuilt index: %w", err)
		}
		if now.Instance != saved.Instance {
			return errors.New("another build replaced the standby's rebuilt index")
		}
		// Saving it again tells the engine how far the live index is now.
		if saved, err = search.SaveJobsPosition(ctx, endpoint, key, search.RebuiltJobs,
			search.JobsCheckpoint{From: now, Source: now.Source, Seq: now.Seq}); err != nil {
			return err
		}
	}
}
