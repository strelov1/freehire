package sources

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestProfessionCategorySitemaps(t *testing.T) {
	// The index carries entries that are not category sitemaps — the platform publishes
	// article and company indexes beside them — and they must not become boards.
	const indexXML = `<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<sitemap><loc>https://www.profession.hu/sitemap-listings-education-hu.xml</loc></sitemap>
<sitemap><loc>https://www.profession.hu/sitemap-listings-itdev-hu.xml</loc></sitemap>
<sitemap><loc>https://www.profession.hu/sitemap-companies-hu.xml</loc></sitemap>
<sitemap><loc>https://www.profession.hu/sitemap-articles-hu.xml</loc></sitemap>
</sitemapindex>`
	http := (&routedHTTP{}).route("sitemap-listings-index-hu.xml", indexXML)
	got, err := ProfessionCategorySitemaps(context.Background(), http)
	if err != nil {
		t.Fatalf("ProfessionCategorySitemaps: %v", err)
	}
	want := map[string]string{
		"education": "https://www.profession.hu/sitemap-listings-education-hu.xml",
		"itdev":     "https://www.profession.hu/sitemap-listings-itdev-hu.xml",
	}
	if !maps.Equal(got, want) {
		t.Errorf("ProfessionCategorySitemaps() = %v, want %v", got, want)
	}
}

// TestProfessionSitemapPostings pins the cheap liveness measure a board harvest needs: how
// many postings a category lists, counted from its sitemap rather than by crawling it. The
// category page listed beside the postings is not one.
func TestProfessionSitemapPostings(t *testing.T) {
	const sitemapXML = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>https://www.profession.hu/allas/tanar-acme-kft-1001</loc></url>
<url><loc>https://www.profession.hu/allas/rendszergazda-acme-kft-1002</loc></url>
<url><loc>https://www.profession.hu/kategoria/oktatas</loc></url>
</urlset>`
	http := (&routedHTTP{}).route("sitemap-listings-education-hu.xml", sitemapXML)
	n, err := ProfessionSitemapPostings(context.Background(), http,
		"https://www.profession.hu/sitemap-listings-education-hu.xml")
	if err != nil {
		t.Fatalf("ProfessionSitemapPostings: %v", err)
	}
	if n != 2 {
		t.Errorf("ProfessionSitemapPostings() = %d, want 2", n)
	}
}

// TestProfessionResolvesTheSitemapIndexOnce pins that a crawl reads the platform's sitemap
// index once however many of its categories it visits.
//
// This is load, not tidiness. The index is where a board's own sitemap is resolved, so
// re-reading it per board scaled with the number of boards — invisible while the crawl was
// the two IT categories, and 23 requests for the same document once the general categories
// joined. Measured live on 2026-09-06, the platform answered the first request and then
// closed the connection on the rest: it rate-limits hard enough that this alone took a
// board harvest from working to reporting every category as unreachable.
func TestProfessionResolvesTheSitemapIndexOnce(t *testing.T) {
	// Each category names a posting: a category sitemap that names none fails the board now.
	fixture := &professionRecorder{routedHTTP: (&routedHTTP{}).
		route("sitemap-listings-index-hu.xml", professionSitemapIndexXML).
		route("sitemap-listings-itdev-hu.xml", professionCategorySitemapXML("https://www.profession.hu/allas/fejleszto-acme-kft-budapest-2990001")).
		route("sitemap-listings-itops-hu.xml", professionCategorySitemapXML("https://www.profession.hu/allas/rendszergazda-acme-kft-gyor-2990002"))}

	src := NewProfession(fixture)
	for _, board := range []string{"itdev", "itops"} {
		if _, err := src.Fetch(context.Background(), CompanyEntry{Provider: "profession", Board: board}); err != nil {
			t.Fatalf("Fetch(%s): %v", board, err)
		}
	}
	indexReads := 0
	for _, u := range fixture.xml {
		if strings.Contains(u, "sitemap-listings-index-hu.xml") {
			indexReads++
		}
	}
	if indexReads != 1 {
		t.Errorf("read the sitemap index %d times across two boards, want 1 (requests: %v)",
			indexReads, fixture.xml)
	}
}

// TestProfessionGetsASingleUseConnectionClient pins that the crawl hands this adapter a
// client of its own rather than the shared one.
//
// The platform mishandles a connection it has already answered on. Measured from the
// production host on 2026-09-06, the ingest run failed both boards in the same second with
// a bare EOF while curl answered the identical URLs twenty seconds earlier — and the crawl
// had been failing that way since 2026-09-04, with the two boards eventually cooled off
// and 716 postings going stale. The shared client pools connections, so a fix that only
// paced the crawl would have left it.
func TestProfessionGetsASingleUseConnectionClient(t *testing.T) {
	shared := NewClient()
	registry := All(shared)
	src, ok := registry["profession"]
	if !ok {
		t.Fatal("profession missing from the registry")
	}
	p, ok := src.(profession)
	if !ok {
		t.Fatalf("registry holds %T, not the profession adapter", src)
	}
	if p.http == nil {
		t.Fatal("profession got no transport")
	}
	if any(p.http) == any(shared) {
		t.Error("profession shares the pooled client; it needs one that does not reuse connections")
	}
	// The taxonomy path builds the registry with no transport at all, and must not panic
	// or invent one on the way to Provider()/marker assertions.
	if got := All(nil)["profession"].Provider(); got != "profession" {
		t.Errorf("transport-free registry Provider() = %q", got)
	}
}

// TestProfessionIsFullBoardListing pins the marker that lets the sweep close unseen postings
// within each category a run crawled: without it a company whose last posting left the category
// never re-enters the crawled-company scope, so that posting was never swept (freehire#5356).
func TestProfessionIsFullBoardListing(t *testing.T) {
	if !FullBoardListingProviders(All(nil))["profession"] {
		t.Error("profession must be registered as fullBoardListing")
	}
	// It is not fullCatalog: two of the platform's 23 categories are crawled, not the catalogue.
	if slices.Contains(FullCatalogProviders(All(nil)), "profession") {
		t.Error("profession crawls a slice of the categories and must not claim fullCatalog")
	}
}

// TestProfessionFailsWhenCategorySitemapNamesNoPosting pins the bar the fullBoardListing
// marker rests on. The board-scoped close takes a board that listed nothing as emptied, so an
// answer that decoded to no posting must fail the board instead: a well-formed document that is
// not a urlset (an error page served as 200) decodes to nothing without an error.
func TestProfessionFailsWhenCategorySitemapNamesNoPosting(t *testing.T) {
	for name, sitemap := range map[string]string{
		"empty urlset": professionCategorySitemapXML(),
		"not a urlset": `<html><body><h1>Service Unavailable</h1></body></html>`,
		"other listings": `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
			`<url><loc>https://www.profession.hu/kategoria/oktatas</loc></url></urlset>`,
	} {
		t.Run(name, func(t *testing.T) {
			http := (&routedHTTP{}).
				route("sitemap-listings-index-hu.xml", professionSitemapIndexXML).
				route("sitemap-listings-itdev-hu.xml", sitemap)
			_, err := NewProfession(http).Fetch(context.Background(), professionEntry())
			if err == nil {
				t.Fatal("a category sitemap naming no posting must fail the board, not read as empty")
			}
			if !strings.Contains(err.Error(), "itdev") {
				t.Errorf("error should name the board: %v", err)
			}
		})
	}
}

// TestProfessionTruncatedSitemapFailsTheBoard pins the other half of the fullBoardListing bar
// against the client the crawl really uses: the platform has served a category sitemap cut short
// (379 bytes of a 76 KB document, see providers/profession.md), and a cut body must fail the
// board rather than decode as a shorter category. Covered here for cut points a strict reader
// could accept: after a whole entry and inside one.
func TestProfessionTruncatedSitemapFailsTheBoard(t *testing.T) {
	full := professionCategorySitemapXML(
		"https://www.profession.hu/allas/backend-fejleszto-acme-kft-budapest-2990578",
		"https://www.profession.hu/allas/rendszergazda-acme-kft-gyor-2990001",
	)
	for name, sitemap := range map[string]string{
		"after an entry": full[:len(full)-len("</urlset>")],
		"mid loc":        full[:len(full)-len("<lastmod>2026-09-02T17:12:04+02:00</lastmod></url></urlset>")],
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				// No Content-Length: the handler's chunked framing ends "cleanly", so only the
				// document's own missing end can reveal the cut.
				_, _ = io.WriteString(w, sitemap)
			}))
			defer srv.Close()
			c := newSingleUseConnClient()
			c.httpClient, c.maxRetries, c.backoff = srv.Client(), 0, nil
			src := NewProfession(c).(profession)
			src.index = &professionIndex{sitemaps: map[string]string{"itdev": srv.URL}}
			jobs, err := src.FetchNew(context.Background(), professionEntry(), func(string) bool { return false })
			if err == nil || len(jobs) != 0 {
				t.Fatalf("got %d jobs and %v, want the cut sitemap to fail the board", len(jobs), err)
			}
		})
	}
}
