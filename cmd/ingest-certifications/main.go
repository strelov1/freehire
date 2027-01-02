// Command ingest-certifications fills the certifications table from the list kept in the
// repository and the Microsoft Learn catalog, closes what a source stopped listing and
// counts the open postings that name each certification (see
// internal/ingest/certifications). Run it on a timer once a day: about a hundred and fifty
// requests to learn.microsoft.com and one search per certification.
//
// It exits non-zero when a source or a count failed, after writing what the rest returned.
// -dry-run fetches and prints without touching the database or search.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/strelov1/freehire/internal/ingest/certifications"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
	"github.com/strelov1/freehire/internal/search/search"
)

func main() { worker.Main(run) }

func run() int {
	dryRun := flag.Bool("dry-run", false, "fetch every source and print what it lists; write nothing")
	only := flag.String("source", "", "read only this provider (curated, microsoft-learn)")
	flag.Parse()

	srcs := pick(certifications.All(sources.NewLongTimeoutClient()), *only)
	if len(srcs) == 0 {
		log.Printf("ingest-certifications: no source named %q", *only)
		return 1
	}
	if *dryRun {
		return dry(context.Background(), srcs)
	}

	ctx, cfg, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()

	counter := certifications.NewCounter(search.NewClient(cfg.MeiliURL, cfg.MeiliKey))
	rep, err := certifications.Run(ctx, db.New(pool), counter, srcs)
	if err != nil {
		log.Printf("ingest-certifications: %v", err)
		return 1
	}
	log.Printf("ingest-certifications done: seen=%d new=%d closed=%d counted=%d count_failed=%d failed=%v",
		rep.Seen, rep.Inserted, rep.Closed, rep.Counted, rep.CountFailed, rep.Failed)
	if len(rep.Failed) > 0 || rep.CountFailed > 0 {
		return 1
	}
	return 0
}

func pick(all []certifications.Source, only string) []certifications.Source {
	if only == "" {
		return all
	}
	for _, s := range all {
		if s.Provider() == only {
			return []certifications.Source{s}
		}
	}
	return nil
}

func dry(ctx context.Context, srcs []certifications.Source) int {
	code := 0
	for _, s := range srcs {
		certs, err := s.Fetch(ctx)
		// A partial fetch still lists what it read; an empty answer is a failure, as in a run.
		if err != nil || len(certs) == 0 {
			fmt.Fprintf(os.Stderr, "%s ERROR %d read: %v\n", s.Provider(), len(certs), err)
			code = 1
		}
		for _, c := range certs {
			fmt.Printf("%s\t%s\t%s\t%s\t%s\t%q\n",
				s.Provider(), c.Slug, c.Category, c.Level, c.Name, certifications.SearchPhrase(c.Slug))
		}
		fmt.Printf("%s: %d certifications\n", s.Provider(), len(certs))
	}
	return code
}
