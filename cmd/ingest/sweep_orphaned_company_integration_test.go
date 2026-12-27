//go:build integration

// Integration test for the company-scope leak behind freehire#5329 (jobgether) and freehire#5356
// (profession). The post-run unseen sweep closes a provider's unseen postings only within the
// companies the run wrote, so when a company's LAST posting left the listing its slug never
// re-entered the crawled set and that posting was never swept. Both adapters read each listing
// whole or fail, so the sweep may close outside the company scope: jobgether by source
// (fullCatalog), profession within each category board (fullBoardListing). Jobylon leaked the
// same way when 629 employers left its sitemap on 2026-12-16, and closes by source since; so do
// karriere.at, which had 928 such postings open on 2026-12-27, Naukrigulf, which had 2,955, and
// Jobs.cz, which had 2,017.
// Run with: go test -tags=integration ./cmd/ingest/
// Requires Docker (testcontainers spins up a throwaway Postgres with the migrations).
package main

import (
	"context"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/pipeline"
	"github.com/strelov1/freehire/internal/ingest/sources"
	sweeppolicy "github.com/strelov1/freehire/internal/ingest/sweep"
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
		window := sweeppolicy.SweepWindowFor(sources.SweepGraceWindows(sources.Taxonomy()), provider)
		ageJobForSweepTest(t, pool, row.ID, window+time.Hour)
		return row.ID
	}

	for _, tc := range []struct {
		provider   string
		externalID string
		// board is the entry the run crawls: empty for a boardless provider.
		board string
	}{
		{"jobgether", externalid.Namespace("", "6b02a8451870ab7f4cb42437"), ""},
		{"jobylon", externalid.Namespace("", "304092"), ""},
		{"karriereat", externalid.Namespace("", "10031495"), ""},
		{"naukrigulf", externalid.Namespace("", "221126000090"), ""},
		{"jobscz", externalid.Namespace("", "2001499427"), ""},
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

// fixtureTransport serves fixed bodies by URL suffix for the adapters under test: an XML sitemap
// or an HTML posting page. A suffix routed to a status answers that status; an unrouted URL
// answers 404, the way a posting the platform took down does.
type fixtureTransport struct {
	bodies map[string]string // url suffix → body
	status map[string]int    // url suffix → HTTP status
}

func (f *fixtureTransport) answer(url string) (string, int, bool) {
	for suffix, code := range f.status {
		if strings.Contains(url, suffix) {
			return "", code, true
		}
	}
	for suffix, body := range f.bodies {
		if strings.Contains(url, suffix) {
			return body, 0, false
		}
	}
	return "", http.StatusNotFound, true
}

func (f *fixtureTransport) get(url string) ([]byte, error) {
	body, code, failed := f.answer(url)
	if failed {
		return nil, &sources.StatusError{Method: "GET", Code: code, URL: url}
	}
	return []byte(body), nil
}

func (f *fixtureTransport) GetXML(_ context.Context, url string, v any) error {
	b, err := f.get(url)
	if err != nil {
		return err
	}
	return xml.Unmarshal(b, v)
}

func (f *fixtureTransport) GetHTML(_ context.Context, url string) (*html.Node, error) {
	b, err := f.get(url)
	if err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(string(b)))
}

// TestRefetchAllSweepClosesNothingTheListingStillNames is the regression test for the two review
// findings on #5393. INGEST_REFETCH_ALL empties the seen-set, so every STORED posting is listed
// as unseen and its page is requested again. A page the crawl then fails to read, or a posting
// past jobgether's maxNew bound, is still named by the listing; before the fix both reached the
// pipeline as silence, the run looked clean, and the new sweep scope closed a live posting.
func TestRefetchAllSweepClosesNothingTheListingStillNames(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)

	// seed stores one open posting and backdates it past the sweep window, the way a posting
	// last seen before a crawl gap looks. It returns the row id.
	seed := func(t *testing.T, provider, externalID, title, company string) int64 {
		t.Helper()
		j, err := job.New(job.Draft{
			Input: jobderive.Input{
				Source: provider, ExternalID: externalID, Title: title,
				Company: company, Location: "Budapest",
				Description: "<p>A posting the listing still carries.</p>",
			},
			URL: "https://example.com/" + externalID,
		})
		if err != nil {
			t.Fatalf("build %s/%s: %v", provider, externalID, err)
		}
		if err := newDBStore(pool, 1, newCrawledSet(), nil, defaultSeenPolicy()).Save(ctx, j); err != nil {
			t.Fatalf("seed %s/%s: %v", provider, externalID, err)
		}
		row, err := q.GetJobBySourceExternalID(ctx, db.GetJobBySourceExternalIDParams{Source: provider, ExternalID: externalID})
		if err != nil {
			t.Fatalf("load %s/%s: %v", provider, externalID, err)
		}
		ageJobForSweepTest(t, pool, row.ID, staleAfter+time.Hour)
		return row.ID
	}
	isOpen := func(id int64) bool {
		row, err := q.GetJob(ctx, id)
		if err != nil {
			t.Fatalf("get %d: %v", id, err)
		}
		return !row.ClosedAt.Valid
	}
	// run crawls one entry under the real seen-set policy with refetchAll, then sweeps exactly
	// as cmd/ingest does, and reports whether the run's stats permitted a close at all.
	run := func(t *testing.T, src sources.Source, e sources.CompanyEntry) pipeline.Stats {
		t.Helper()
		seen := defaultSeenPolicy()
		seen.refetchAll = true
		crawled := newCrawledSet()
		runner := pipeline.Runner{Registry: map[string]sources.Source{src.Provider(): src}, Store: newDBStore(pool, 1, crawled, nil, seen)}
		runStats, err := runner.Run(ctx, []sources.CompanyEntry{e})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if failed := sweep(ctx, q, sources.Taxonomy(), runStats, crawled, nil, false, false); failed != 0 {
			t.Fatalf("sweep reported %d failures", failed)
		}
		return runStats[src.Provider()]
	}

	// profession: one stored posting whose page answers 503, and one of ANOTHER company that
	// reads fine. The failed employer's live posting must stay open.
	const (
		itdevURL     = "https://www.profession.hu/sitemap-listings-itdev-hu.xml"
		failedURL    = "https://www.profession.hu/allas/rendszergazda-gone-kft-gyor-2990001"
		healthyURL   = "https://www.profession.hu/allas/backend-fejleszto-here-kft-budapest-2990002"
		professionCo = "Profession.hu — IT development"
	)
	failedRow := seed(t, "profession", externalid.Namespace("itdev", "2990001"), "Rendszergazda", "Gone Kft.")
	sitemap := `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
		`<url><loc>` + failedURL + `</loc></url><url><loc>` + healthyURL + `</loc></url></urlset>`
	posting := func(id, title, company string) string {
		return `<!doctype html><html><head><script type="application/ld+json">{"@context":"https://schema.org","@graph":[{"@type":"JobPosting","title":"` + title +
			`","datePosted":"2026-09-01","hiringOrganization":{"name":"` + company + `"},"jobLocation":{"address":{"addressCountry":"HU"}}}]}</script></head>` +
			`<body><div class="address-data">Budapest</div><section id="tasks"><h2>Feladatok</h2><ul><li>Linux szerverek üzemeltetése</li></ul></section></body></html>`
	}
	transport := &fixtureTransport{
		bodies: map[string]string{
			"sitemap-listings-index-hu.xml": `<?xml version="1.0" encoding="UTF-8"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
				`<sitemap><loc>` + itdevURL + `</loc></sitemap></sitemapindex>`,
			"sitemap-listings-itdev-hu.xml": sitemap,
			"-2990002":                      posting("2990002", "Backend fejlesztő", "Here Kft."),
		},
		status: map[string]int{"-2990001": http.StatusServiceUnavailable},
	}
	professionSrc := sources.NewProfession(transport)
	professionStats := run(t, professionSrc, sources.CompanyEntry{Company: professionCo, Provider: "profession", Board: "itdev"})
	if got := professionStats.Unreadable; got != 1 {
		t.Errorf("profession Unreadable = %d, want 1 (the page the crawl could not read)", got)
	}
	if !isOpen(failedRow) {
		t.Error("profession: a live posting whose page the crawl could not read was closed")
	}

	// jobgether: three stored postings re-listed as unseen, a bound of one page, so two are
	// deferred. A boardless posting is stored under Namespace("", id), as the pipeline writes it. All three are still named by the sitemap and must stay open. A fourth stored
	// posting belongs to an employer whose every posting left the sitemap: only the source-wide
	// close reaches it, and the deferred postings must not hold that close back.
	const (
		offersIndex = "https://jobgether.com/sitemap/index-offers.xml"
		offersShard = "https://jobgether.com/sitemap/offers-1.xml"
		offerA      = "https://jobgether.com/offer/6b02a8451870ab7f4cb42437-servicenow-developer"
		offerB      = "https://jobgether.com/offer/6abefb618a27695aea18f543-engenheiro-dados"
		offerC      = "https://jobgether.com/offer/6aaaaaaa8a27695aea000002-third-posting"
		jobgetherCo = "Jobgether"
	)
	shard := `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
		`<url><loc>` + offerA + `</loc></url><url><loc>` + offerB + `</loc></url><url><loc>` + offerC + `</loc></url></urlset>`
	jobgetherTransport := &fixtureTransport{
		bodies: map[string]string{
			"index-offers.xml": `<?xml version="1.0" encoding="UTF-8"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
				`<sitemap><loc>` + offersShard + `</loc></sitemap></sitemapindex>`,
			"offers-1.xml":             shard,
			"6b02a8451870ab7f4cb42437": `<html><head><script type="application/ld+json">{"@context":"https://schema.org","@type":"JobPosting","title":"ServiceNow Developer","description":"<p>Build and run integrations.</p>","datePosted":"2026-11-22","hiringOrganization":{"name":"General Dynamics Information Technology"}}</script></head><body></body></html>`,
			"6abefb618a27695aea18f543": `<html><head><script type="application/ld+json">{"@context":"https://schema.org","@type":"JobPosting","title":"Engenheiro de Dados","description":"<p>Modelos e pipelines.</p>","datePosted":"2026-11-22","hiringOrganization":{"name":"Vaga TI"}}</script></head><body></body></html>`,
			"6aaaaaaa8a27695aea000002": `<html><head><script type="application/ld+json">{"@context":"https://schema.org","@type":"JobPosting","title":"Third Posting","description":"<p>Something else entirely.</p>","datePosted":"2026-11-22","hiringOrganization":{"name":"Third Kft."}}</script></head><body></body></html>`,
		},
	}
	jobgetherSrc := sources.NewJobgetherBounded(jobgetherTransport, 1)
	jobgetherRows := []int64{
		seed(t, "jobgether", externalid.Namespace("", "6b02a8451870ab7f4cb42437"), "ServiceNow Developer", "General Dynamics Information Technology"),
		seed(t, "jobgether", externalid.Namespace("", "6abefb618a27695aea18f543"), "Engenheiro de Dados", "Vaga TI"),
		seed(t, "jobgether", externalid.Namespace("", "6aaaaaaa8a27695aea000002"), "Third Posting", "Third Kft."),
	}
	leftRow := seed(t, "jobgether", externalid.Namespace("", "6aaaaaaa8a27695aea000009"), "Left Posting", "Left Kft.")
	jobgetherStats := run(t, jobgetherSrc, sources.CompanyEntry{Company: jobgetherCo, Provider: "jobgether"})
	if jobgetherStats.Deferred != 2 || jobgetherStats.Unreadable != 0 {
		t.Errorf("jobgether Deferred = %d, Unreadable = %d; want 2 and 0 (the postings past the bound)",
			jobgetherStats.Deferred, jobgetherStats.Unreadable)
	}
	for i, id := range jobgetherRows {
		if !isOpen(id) {
			t.Errorf("jobgether: stored posting %d the sitemap still names was closed", i)
		}
	}
	if isOpen(leftRow) {
		t.Error("jobgether: the posting of an employer that left the sitemap stayed open behind the deferred postings")
	}
}
