//go:build integration

package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/linkimport"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

const (
	otherSite    = "gist.fa.us2.oraclecloud.com/CX_1"
	failingSite  = "gist.fa.us2.oraclecloud.com/CX_2"
	groupSite    = "gist.fa.us2.oraclecloud.com/CX_3"
	liveSite     = "gist.fa.us2.oraclecloud.com/CX_4"
	repeatedSite = "gist.fa.us2.oraclecloud.com/CX_9"
)

// repeatedSiteFixture is an Oracle tenant whose live sites together list what CX_9 lists, and the
// employer's careers page that leads to CX_9. Of the live sites the first does not hold the posting,
// the second does not answer, and the third lists it under the parent company's name.
type repeatedSiteFixture struct{}

func (repeatedSiteFixture) Provider() string { return "oracle" }
func (repeatedSiteFixture) Fetch(_ context.Context, e sources.CompanyEntry) ([]sources.Job, error) {
	switch e.Board {
	case otherSite:
		return nil, nil
	case failingSite:
		return nil, errors.New("no answer")
	}
	host, site, _ := strings.Cut(e.Board, "/")
	return []sources.Job{{ExternalID: "3735", URL: "https://" + host + "/hcmUI/CandidateExperience/en/sites/" + site + "/job/3735",
		Title: "Senior Java Software Engineer", Company: e.Company, Description: "Build Java services from the employer's native ATS."}}, nil
}
func (repeatedSiteFixture) RepeatedOn(_ context.Context, _ string, live []string) []string {
	return live
}
func (repeatedSiteFixture) Resolve(context.Context, string) (string, string, string, bool) {
	return "", "", "", false
}
func (repeatedSiteFixture) ResolveCompany(context.Context, string) (string, string, string, bool) {
	return "oracle", repeatedSite, "https://gist.fa.us2.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_9", true
}

func TestLinkedInDiscoveryKeepsToTheLiveBoardARepeatedOneCopies(t *testing.T) {
	pool := testdb.Pool(t)
	ctx, q := context.Background(), db.New(pool)
	catalog := boardcatalog.NewQueriesRepository(q)
	for _, board := range []string{otherSite, failingSite, groupSite, liveSite, repeatedSite} {
		company := "Gist Limited"
		if board == groupSite {
			company = "Gist Group"
		}
		if _, err := boardcatalog.NewInserter(catalog, sources.Taxonomy()).Insert(ctx, boardcatalog.InsertInput{Provider: "oracle", Board: board, Company: company}, boardcatalog.StatusActive); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := catalog.Retire(ctx, "oracle", repeatedSite, ""); err != nil {
		t.Fatal(err)
	}
	registry := sources.Taxonomy()
	registry["oracle"] = repeatedSiteFixture{}
	resolver := newNativeDiscovery(pool, registry, newDBStore(pool, 1, nil, newWriteTally(), defaultSeenPolicy()))
	resolver.importer = linkimport.New(pool, q, nil, nil, registry, repeatedSiteFixture{})
	stored := func(when, want string) {
		t.Helper()
		var got string
		if err := pool.QueryRow(ctx, `SELECT concat_ws(' ',
			(SELECT string_agg(board, ' ' ORDER BY board) FROM boards WHERE status IN ('pending', 'active')),
			(SELECT string_agg(source || ' ' || external_id, ' ') FROM jobs WHERE closed_at IS NULL))`).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: live boards and open postings = %q, %v; want %q", when, got, err, want)
		}
	}

	entry := sources.CompanyEntry{Provider: "linkedin", Board: "software engineer"}
	posting := sources.Job{ExternalID: "4472812273", Title: "Senior Java Software Engineer", Company: "Gist Limited", URL: "https://www.linkedin.com/jobs/view/4472812273/",
		ApplyMethod: sources.ApplyExternal, CompanyWebsite: "https://www.gistworld.com"}
	if err := resolver.Resolve(ctx, entry, posting); err != nil {
		t.Fatal(err)
	}
	const boards = otherSite + " " + failingSite + " " + groupSite + " " + liveSite
	stored("employer's careers page", boards)

	posting.ExternalApplyURL = "https://gist.fa.us2.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_9/job/3735"
	if err := resolver.Resolve(ctx, entry, posting); err != nil {
		t.Fatal(err)
	}
	stored("application link", boards+" oracle "+liveSite+":3735")

	origin, err := job.New(job.Draft{Input: jobderive.Input{Source: "linkedin", ExternalID: posting.ExternalID, Title: posting.Title, Company: posting.Company, Description: "Old LinkedIn discovery."}, URL: posting.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.UpsertJob(ctx, origin.Fields().UpsertParams()); err != nil {
		t.Fatal(err)
	}
	report, err := reconcileLinkedInOwnership(ctx, q, ownershipPostingFixture{posting: posting}, resolver, 0)
	if err != nil || report.Retired != 1 {
		t.Fatalf("ownership report = %+v, %v; want the LinkedIn copy retired", report, err)
	}
	stored("old LinkedIn copy", boards+" oracle "+liveSite+":3735")
}
