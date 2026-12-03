// Command sync-searches makes the keyword-search boards of the aggregators (LinkedIn, Indeed,
// Careerjet, Jooble, WhatJobs …) match one shared file, kept outside this repository so the list
// grows without a release. Each block of the file is providers × keywords × regions:
//
//	groups:
//	  it: &it [software engineer, data engineer]
//	searches:
//	  - providers: [linkedin, indeed]
//	    keywords: [*it, rust developer]
//	    regions: [Germany, Remote]
//	    tenants: {pages: 3, jobage: 7}
//
// A search in the file and not in the catalogue is added as pending. A curator board of a
// provider the file names, and not in the file, is retired (its postings closed as
// 'board_retired'); boards users submitted and providers the file does not name are never
// touched. A search already registered keeps its stored tenants.
//
// It reports by default and writes only under --apply. A run that would retire more than
// --max-retire boards refuses, so a truncated or mistyped file cannot empty the catalogue.
//
//	go run ./cmd/sync-searches search-keywords.yml
//	go run ./cmd/sync-searches --apply search-keywords.yml
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

func main() { worker.Main(run) }

func run() int {
	flags := flag.NewFlagSet("sync-searches", flag.ContinueOnError)
	apply := flags.Bool("apply", false, "write the additions and retirements; without it the run only reports")
	maxRetire := flags.Int("max-retire", 25, "refuse a run that would retire more boards than this")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		log.Print("usage: sync-searches [--apply] [--max-retire N] <search-keywords.yml>")
		return 2
	}
	want, err := loadSpec(flags.Arg(0))
	if err != nil {
		log.Printf("sync-searches: %v", err)
		return 1
	}
	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("sync-searches: database: %v", err)
		return 1
	}
	defer cleanup()
	repo := boardcatalog.NewQueriesRepository(db.New(pool))
	if err := syncSearches(ctx, repo, boardcatalog.NewInserter(repo, sources.Taxonomy()), want, *apply, *maxRetire); err != nil {
		log.Printf("sync-searches: %v", err)
		return 1
	}
	return 0
}

type catalogue interface {
	ListActiveForProvider(context.Context, string) ([]boardcatalog.Board, error)
	Retire(ctx context.Context, provider, board, region string) (boardcatalog.Retirement, error)
}

type inserter interface {
	Insert(context.Context, boardcatalog.InsertInput, boardcatalog.Status) (boardcatalog.Board, error)
}

func syncSearches(ctx context.Context, repo catalogue, ins inserter, want desired, apply bool, maxRetire int) error {
	live := map[string][]boardcatalog.Board{}
	for prov := range want.Managed {
		boards, err := repo.ListActiveForProvider(ctx, prov)
		if err != nil {
			return fmt.Errorf("list %s: %w", prov, err)
		}
		live[prov] = boards
	}
	p := planSync(want, live)
	for _, in := range p.Add {
		log.Printf("sync-searches: add provider=%s keyword=%q region=%q", in.Provider, in.Board, in.Region)
	}
	for _, b := range p.Retire {
		log.Printf("sync-searches: retire provider=%s keyword=%q region=%q id=%d", b.Provider, b.Board, b.Region, b.ID)
	}
	log.Printf("sync-searches: file=%d searches, add=%d retire=%d", len(want.Boards), len(p.Add), len(p.Retire))
	if len(p.Retire) > maxRetire {
		return fmt.Errorf("would retire %d boards, over --max-retire=%d; nothing written (raise it if this is intended)", len(p.Retire), maxRetire)
	}
	if !apply {
		log.Print("sync-searches: dry run, nothing written; pass --apply")
		return nil
	}
	added, closed := 0, int64(0)
	for _, in := range p.Add {
		b, err := ins.Insert(ctx, in, boardcatalog.StatusPending)
		if errors.Is(err, boardcatalog.ErrDuplicateBoard) {
			continue // registered between the read and this write
		}
		if err != nil {
			return fmt.Errorf("add %s %q %q: %w", in.Provider, in.Board, in.Region, err)
		}
		if b.Status == boardcatalog.StatusRejected {
			log.Printf("sync-searches: rejected provider=%s keyword=%q region=%q: %s", in.Provider, in.Board, in.Region, b.RejectedReason)
			continue
		}
		added++
	}
	for _, b := range p.Retire {
		r, err := repo.Retire(ctx, b.Provider, b.Board, b.Region)
		if err != nil {
			// Retire is not one transaction: a board it marked retired may keep open postings, and
			// this command no longer sees it. Re-retiring through add-board closes them.
			return fmt.Errorf("retire %s %q %q: %w (finish with: add-board --retire --provider=%s --board=%q --region=%q --apply)",
				b.Provider, b.Board, b.Region, err, b.Provider, b.Board, b.Region)
		}
		closed += r.Closed
	}
	log.Printf("sync-searches: applied added=%d retired=%d postings_closed=%d", added, len(p.Retire), closed)
	return nil
}
