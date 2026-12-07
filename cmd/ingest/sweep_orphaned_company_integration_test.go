//go:build integration

// Integration test for the company-scope leak behind freehire#5329 (jobgether) and freehire#5356
// (profession). The post-run unseen sweep closes a provider's unseen postings only within the
// companies the run wrote, so when a company's LAST posting left the listing its slug never
// re-entered the crawled set and that posting was never swept. Both adapters read each listing
// whole or fail, so the sweep may close outside the company scope: jobgether by source
// (fullCatalog), profession within each category board (fullBoardListing).
// Run with: go test -tags=integration ./cmd/ingest/
// Requires Docker (testcontainers spins up a throwaway Postgres with the migrations).
package main

import (
	"context"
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

// oneCompanySource lists one live posting for whichever company the entry names, so a run that
// crawls company A writes A and nothing of company B.
type oneCompanySource struct{ provider string }

func (s oneCompanySource) Provider() string { return s.provider }

func (s oneCompanySource) Fetch(_ context.Context, e sources.CompanyEntry) ([]sources.Job, error) {
	return []sources.Job{{
		ExternalID:  "live-1",
		Title:       "Engineer",
		Company:     e.Company,
		Location:    "Budapest",
		Description: "<p>A posting the listing still carries.</p>",
		URL:         "https://example.com/live-1",
	}}, nil
}

func TestSweepClosesThePostingOfACompanyThatLeftTheListing(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)

	// The stored row is under the identity each adapter's listing gives a posting.
	seed := func(t *testing.T, provider, externalID string) int64 {
		t.Helper()
		j, err := job.New(job.Draft{
			Input: jobderive.Input{
				Source: provider, ExternalID: externalID, Title: "Engineer",
				Company: "Gone Kft.", Location: "Budapest",
				Description: "<p>A posting whose company left the listing.</p>",
			},
			URL: "https://example.com/gone-1",
		})
		if err != nil {
			t.Fatalf("build %s/%s: %v", provider, externalID, err)
		}
		store := newDBStore(pool, 1, newCrawledSet(), nil, defaultSeenPolicy())
		if err := store.Save(ctx, j); err != nil {
			t.Fatalf("seed %s/%s: %v", provider, externalID, err)
		}
		row, err := q.GetJobBySourceExternalID(ctx, db.GetJobBySourceExternalIDParams{Source: provider, ExternalID: externalID})
		if err != nil {
			t.Fatalf("load %s/%s: %v", provider, externalID, err)
		}
		ageJobForSweepTest(t, pool, row.ID, staleAfter+time.Hour)
		return row.ID
	}

	for _, tc := range []struct {
		provider   string
		externalID string
		// board is the entry the run crawls: empty for the boardless jobgether.
		board string
	}{
		{"jobgether", "6b02a8451870ab7f4cb42437", ""},
		{"profession", externalid.Namespace("itdev", "2990001"), "itdev"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			registry := sources.Taxonomy()
			gone := seed(t, tc.provider, tc.externalID)

			// A clean run that lists and writes ANOTHER company's posting: Gone Kft. has no
			// posting left to be written, so it never enters the crawled set.
			crawled := newCrawledSet()
			store := newDBStore(pool, 1, crawled, nil, defaultSeenPolicy())
			runner := pipeline.Runner{Registry: map[string]sources.Source{tc.provider: oneCompanySource{tc.provider}}, Store: store}
			runStats, err := runner.Run(ctx, []sources.CompanyEntry{{Company: "Still Here Kft.", Provider: tc.provider, Board: tc.board}})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if failed := sweep(ctx, q, registry, runStats, crawled, nil, false, false); failed != 0 {
				t.Fatalf("sweep reported %d failures", failed)
			}

			row, err := q.GetJob(ctx, gone)
			if err != nil {
				t.Fatalf("get %d: %v", gone, err)
			}
			if !row.ClosedAt.Valid {
				t.Error("the posting of a company that left the listing must close after a clean run")
			}
		})
	}
}
