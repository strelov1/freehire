// Command ingest-events crawls tech events (hackathons, conferences, CTFs, programming
// contests) from public event platforms into the events table, closes the ones that
// ended or were withdrawn and folds the same event listed by two sources (see
// internal/ingest/events). Run it on a timer a few times a day; it is light (about fifty
// requests, a few thousand rows) and independent of the job crawl.
//
// It exits non-zero when any source failed, after writing what the others returned.
// -dry-run fetches and prints a per-source summary without touching the database.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/events"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

func main() { worker.Main(run) }

func run() int {
	dryRun := flag.Bool("dry-run", false, "fetch every source and print a summary; write nothing")
	only := flag.String("source", "", "crawl only this provider (e.g. devpost)")
	flag.Parse()

	// The developers.events file is about 4 MB; the long-timeout client reads it in one go.
	srcs := pick(events.All(sources.NewLongTimeoutClient()), *only)
	if len(srcs) == 0 {
		log.Printf("ingest-events: no source named %q", *only)
		return 1
	}
	if *dryRun {
		return dry(context.Background(), srcs)
	}

	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()

	rep, err := events.Run(ctx, db.New(pool), srcs)
	if err != nil {
		log.Printf("ingest-events: %v", err)
		return 1
	}
	log.Printf("ingest-events done: seen=%d new=%d closed=%d duplicates_relinked=%d failed=%v",
		rep.Seen, rep.Inserted, rep.Closed, rep.Linked, rep.Failed)
	if len(rep.Failed) > 0 {
		return 1
	}
	return 0
}

func pick(all []events.Source, only string) []events.Source {
	if only == "" {
		return all
	}
	for _, s := range all {
		if s.Provider() == only {
			return []events.Source{s}
		}
	}
	return nil
}

func dry(ctx context.Context, srcs []events.Source) int {
	code := 0
	for _, s := range srcs {
		evs, err := events.Fetch(ctx, s)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%-18s ERROR %v\n", s.Provider(), err)
			code = 1
			continue
		}
		var sample []string
		for _, e := range evs[:min(3, len(evs))] {
			sample = append(sample, fmt.Sprintf("%s (%s, %s, %s)", e.Title, e.StartsAt.Format("2006-01-02"), e.Format, e.Country))
		}
		fmt.Printf("%-18s %4d  %s\n", s.Provider(), len(evs), strings.Join(sample, "; "))
	}
	return code
}
