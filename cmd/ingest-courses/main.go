// Command ingest-courses crawls online courses and learning paths from public course
// catalogues into the courses table and closes the ones a source stopped listing (see
// internal/ingest/courses). Run it once a day: about sixty requests and thirty thousand
// rows, independent of the job crawl.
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
	"slices"

	"github.com/strelov1/freehire/internal/ingest/courses"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

func main() { worker.Main(run) }

func run() int {
	dryRun := flag.Bool("dry-run", false, "fetch every source and print a summary; write nothing")
	only := flag.String("source", "", "crawl only this provider (e.g. coursera)")
	flag.Parse()

	// The Microsoft catalog is over 1 MB in one response; the long-timeout client reads it.
	srcs := courses.All(sources.NewLongTimeoutClient())
	if *only != "" {
		srcs = slices.DeleteFunc(srcs, func(s courses.Source) bool { return s.Provider() != *only })
	}
	if len(srcs) == 0 {
		log.Printf("ingest-courses: no source named %q", *only)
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

	rep, err := courses.Run(ctx, db.New(pool), srcs)
	if err != nil {
		log.Printf("ingest-courses: %v", err)
		return 1
	}
	log.Printf("ingest-courses done: seen=%d new=%d rejected=%d closed=%d failed=%v",
		rep.Seen, rep.Inserted, rep.Rejected, rep.Closed, rep.Failed)
	if len(rep.Failed) > 0 {
		return 1
	}
	return 0
}

// dry prints how many courses each source returns and how many of them carry each field.
func dry(ctx context.Context, srcs []courses.Source) int {
	code := 0
	for _, s := range srcs {
		list, err := s.Fetch(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%-16s ERROR %v\n", s.Provider(), err)
			code = 1
			continue
		}
		var lang, level, duration, free, skills, certs int
		for _, c := range list {
			lang += min(len(c.Language), 1)
			level += min(len(c.Level), 1)
			skills += min(len(c.Skills), 1)
			certs += min(len(c.Certifications), 1)
			if c.DurationHours != nil {
				duration++
			}
			if c.IsFree != nil && *c.IsFree {
				free++
			}
		}
		fmt.Printf("%-16s %6d courses; with language %d, level %d, duration %d, free %d, skills %d, certifications %d\n",
			s.Provider(), len(list), lang, level, duration, free, skills, certs)
	}
	return code
}
