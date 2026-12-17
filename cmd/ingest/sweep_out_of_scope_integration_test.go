//go:build integration

// Integration test for the stale-job close of a run that read only part of a provider's boards.
// A --shard=i/n run (or --board/--region) closes the unseen postings of the companies it crawled,
// and the company scope used to cover every board of the provider. Instahyre has three boards, one
// per company-size bucket and one per shard, and an employer can have postings in more than one
// bucket: when one shard recovered before the others, its run closed that employer's postings on
// the buckets it never read, and they reopened only when those shards read them again. The close
// now leaves the boards the run was not given alone, exactly as it leaves a board it skipped, and
// only those: boards named with a colon ("employer:bucket", adp's shape) share the text before it,
// and leaving one out must not shield its siblings.
// Run with: go test -tags=integration ./cmd/ingest/
// Requires Docker (testcontainers spins up a throwaway Postgres with the migrations).
package main

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ingest/pipeline"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/externalid"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// liveAcmeSource lists the one posting Acme still has, on whichever board it is asked to read.
type liveAcmeSource struct{ provider string }

func (s liveAcmeSource) Provider() string { return s.provider }

func (s liveAcmeSource) Fetch(_ context.Context, e sources.CompanyEntry) ([]sources.Job, error) {
	return []sources.Job{{
		ExternalID:  "live",
		Title:       "Backend Engineer",
		Company:     "Acme Corp",
		Location:    "Bengaluru, India",
		Description: "<p>A posting the crawl lists this run.</p>",
		URL:         "https://example.com/" + e.Board + "/live",
	}}, nil
}

func TestShardRunLeavesTheBoardsOfOtherShardsOpen(t *testing.T) {
	// Postings the boards no longer list, all unseen for longer than the sweep window: one
	// employer on the board this shard reads and on the boards of the two other shards, and
	// another employer the run writes nothing for.
	type posting struct{ name, board, company string }
	var (
		goneHere       = posting{"Acme on the shard's board", "1", "Acme Corp"}
		goneElsewhere  = posting{"Acme on a board of another shard", "2", "Acme Corp"}
		goneThere      = posting{"Acme on a board of a third shard", "3", "Acme Corp"}
		strayElsewhere = posting{"another employer on a board of another shard", "2", "Other Corp"}
		strayHere      = posting{"another employer on the shard's board", "1", "Other Corp"}
		unwritable     = posting{"Acme on the shard's board, a row no UPDATE can write", "1", "Acme Corp"}
	)
	postings := []posting{goneHere, goneElsewhere, goneThere, strayElsewhere, strayHere}

	for _, naming := range []struct{ name, prefix string }{
		{"plain board names", ""},
		{"boards named with a colon", "acme:"},
	} {
		// The three buckets are boards "1", "2" and "3", under the prefix the naming gives them.
		boardName := func(bucket string) string { return naming.prefix + bucket }
		for _, tc := range []struct {
			name     string
			provider string
			bySource bool // a fullCatalog provider that read cleanly is swept by source, not by company
			fallback bool // a row the bulk UPDATE cannot write, so the row-by-row fallback does the close
			// wantClosed are the postings that must be closed afterwards; every other must stay open.
			wantClosed []posting
		}{
			// Company scope: only an employer the run wrote a posting for is closed, and only on a
			// board it read.
			{"company scope", "instahyre", false, false, []posting{goneHere}},
			{"company scope, row by row", "instahyre", false, true, []posting{goneHere}},
			// Source scope: any unseen posting of a board it read, whoever the employer.
			{"source scope", "habr_career", true, false, []posting{goneHere, strayHere}},
			{"source scope, row by row", "habr_career", true, true, []posting{goneHere, strayHere}},
		} {
			t.Run(naming.name+": "+tc.name, func(t *testing.T) {
				registry := sources.Taxonomy()
				if slices.Contains(sources.FullCatalogProviders(registry), tc.provider) != tc.bySource {
					t.Fatalf("fixture: %s must be fullCatalog exactly when the case sweeps by source", tc.provider)
				}
				pool := testdb.Pool(t)
				ctx := context.Background()
				q := db.New(pool)

				seed := func(p posting, id string) int64 {
					t.Helper()
					externalID := externalid.Namespace(boardName(p.board), id)
					j, err := job.New(job.Draft{
						Input: jobderive.Input{
							Source: tc.provider, ExternalID: externalID, Title: "Data Engineer " + id,
							Company: p.company, Location: "Bengaluru, India",
							Description: "<p>A posting the board no longer lists.</p>",
						},
						URL: "https://example.com/" + externalID,
					})
					if err != nil {
						t.Fatalf("build %s: %v", externalID, err)
					}
					if err := newDBStore(pool, 1, newCrawledSet(), nil, defaultSeenPolicy()).Save(ctx, j); err != nil {
						t.Fatalf("seed %s: %v", externalID, err)
					}
					row, err := q.GetJobBySourceExternalID(ctx, db.GetJobBySourceExternalIDParams{Source: tc.provider, ExternalID: externalID})
					if err != nil {
						t.Fatalf("load %s: %v", externalID, err)
					}
					ageJobForSweepTest(t, pool, row.ID, staleAfter+24*time.Hour)
					return row.ID
				}
				ids := make(map[posting]int64, len(postings))
				for i, p := range postings {
					ids[p] = seed(p, "gone-"+strconv.Itoa(i))
				}
				wantFailed := 0
				if tc.fallback {
					// The bulk UPDATE fails on this row, so the sweep closes row by row, skips it and
					// reports the failure.
					blockCloseFor(t, pool, seed(unwritable, "unwritable"))
					wantFailed = 1
				}

				// The catalogue holds the three buckets under their own labels (Config.Shard deals out
				// companies, so one label would put every bucket on shard 1); this run is shard 1 of 3.
				catalog := []sources.CompanyEntry{
					{Company: "Instahyre small companies", Provider: tc.provider, Board: boardName("1")},
					{Company: "Instahyre large companies", Provider: tc.provider, Board: boardName("2")},
					{Company: "Instahyre medium companies", Provider: tc.provider, Board: boardName("3")},
				}
				crawl := sources.Config{Provider: tc.provider, Sources: catalog}.Shard(1, 3).Sources
				if len(crawl) != 1 || crawl[0].Board != boardName("1") {
					t.Fatalf("fixture: shard 1 of 3 must crawl board %q alone, got %v", boardName("1"), crawl)
				}
				crawled := newCrawledSet()
				runner := pipeline.Runner{
					Registry: map[string]sources.Source{tc.provider: liveAcmeSource{tc.provider}},
					Store:    newDBStore(pool, 1, crawled, nil, defaultSeenPolicy()),
				}
				runStats, err := runner.Run(ctx, crawl)
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if got := runStats[tc.provider].Ingested; got != 1 {
					t.Fatalf("fixture: the run ingested %d postings, want Acme's live one", got)
				}

				runStats.SkipBoards(pipeline.OutOfScopeBoards(catalog, crawl))
				if failed := sweep(ctx, q, registry, runStats, crawled, pipeline.AmbiguousBoardNames(catalog, registry), false, false); failed != wantFailed {
					t.Fatalf("sweep reported %d failures, want %d", failed, wantFailed)
				}

				for _, p := range postings {
					row, err := q.GetJob(ctx, ids[p])
					if err != nil {
						t.Fatalf("get %q: %v", p.name, err)
					}
					if want := slices.Contains(tc.wantClosed, p); row.ClosedAt.Valid != want {
						t.Errorf("%s: closed = %v, want %v", p.name, row.ClosedAt.Valid, want)
					}
				}
			})
		}
	}
}
