package ats

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"golang.org/x/net/html"
)

// breezy adapts Breezy career boards. The board is the company's Breezy subdomain (e.g.
// "agbo" for agbo.breezy.hr). The /json listing is fully structured (title, location,
// remote flag, posted date) but omits the description; each position's page is
// server-rendered HTML carrying a schema.org JobPosting ld+json block, so the description
// comes from a per-position detail fetch (bounded-concurrency), like the other detail
// adapters.
// breezyHTTP is the transport breezy needs: a JSON listing plus HTML detail pages.
type breezyHTTP interface {
	kit.JSONGetter
	kit.HTMLGetter
}

type breezy struct {
	http breezyHTTP
}

// NewBreezy builds the Breezy adapter over the given HTTP client.
func NewBreezy(c breezyHTTP) kit.Source { return breezy{http: c} }

func (breezy) Provider() string { return "breezy" }

// fullBoardListing: the /json listing is a single unpaginated request returning the board's
// whole postings array. Detail fetches are best-effort per posting. See the fullBoardListing
// interface for the bar.
func (breezy) FullBoardListing() {}

// emptyBoardListing: an unknown or retired board answers 404 with an HTML
// page, and an emptied one answers 200 with a bare []; a null body fails Fetch. See the emptyBoardListing interface for the bar.
func (breezy) EmptyBoardListing() {}

// breezyPosting is one item from the /json listing. The description is not here — it
// lives on the position page (see detail).
type breezyPosting struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Location struct {
		City    string `json:"city"`
		Country struct {
			Name string `json:"name"`
		} `json:"country"`
		IsRemote bool `json:"is_remote"`
	} `json:"location"`
	PublishedDate string `json:"published_date"`
}

func (b breezy) Fetch(ctx context.Context, e kit.CompanyEntry) ([]kit.Job, error) {
	url := fmt.Sprintf("https://%s.breezy.hr/json", e.Board)

	var postings []breezyPosting
	if err := b.http.GetJSON(ctx, url, &postings); err != nil {
		return nil, fmt.Errorf("breezy: list board %s: %w", e.Board, err)
	}
	if postings == nil {
		return nil, kit.ErrListingAbsent("breezy", e.Board, "postings")
	}

	return kit.FetchDetails(postings, kit.DefaultDetailWorkers, func(p breezyPosting) (kit.Job, bool) {
		return b.detail(ctx, e, p)
	}), nil
}

// detail fetches one position page for its JobPosting description, mapping the listing
// fields plus that description to a Job. A description-less job is useless to enrichment, so
// the posting is not stored either way — but a page the platform reports gone is dropped
// (ok=false) while a page this crawl could not read, or that answered with no description at
// all, comes back as an unreadableDetail marker: the page is the only source of the body, and
// a dropped posting is indistinguishable from one taken down.
func (b breezy) detail(ctx context.Context, e kit.CompanyEntry, p breezyPosting) (kit.Job, bool) {
	root, err := b.http.GetHTML(ctx, p.URL)
	if err != nil {
		if kit.DetailUnreadable(err) {
			return kit.UnreadableDetail(p.ID, p.URL, e.Company), true
		}
		return kit.Job{}, false
	}
	desc, ok := breezyDescription(root)
	if !ok {
		return kit.UnreadableDetail(p.ID, p.URL, e.Company), true
	}

	location := kit.JoinNonEmpty(p.Location.City, p.Location.Country.Name)
	return kit.Job{
		ExternalID:  p.ID,
		URL:         p.URL,
		Title:       p.Name,
		Company:     e.Company,
		Location:    location,
		Description: kit.SanitizeHTML(html.UnescapeString(desc)),
		// is_remote is the authoritative structured signal; isRemote(location) is only a
		// fallback (never the title, which false-positives on "Remote …" role names).
		Remote:   p.Location.IsRemote || kit.IsRemote(location),
		WorkMode: kit.WorkModeFromRemote(p.Location.IsRemote),
		PostedAt: kit.ParseRFC3339(p.PublishedDate),
	}, true
}

// breezyDescription returns the description from the page's JobPosting ld+json, with
// ok=false when no such block is present or its description is empty.
func breezyDescription(root *html.Node) (string, bool) {
	var p struct {
		Description string `json:"description"`
	}
	if kit.LDJobPosting(root, &p) && p.Description != "" {
		return p.Description, true
	}
	// Some boards no longer emit the JobPosting ld+json but still server-render the body
	// in <div class="description">.
	var div *html.Node
	kit.Walk(root, func(n *html.Node) bool {
		if div != nil {
			return false
		}
		if n.Type == html.ElementNode && slices.Contains(strings.Fields(kit.Attr(n, "class")), "description") {
			div = n
			return false
		}
		return true
	})
	if div == nil || kit.TextContent(div) == "" {
		return "", false
	}
	var b strings.Builder
	for c := div.FirstChild; c != nil; c = c.NextSibling {
		_ = html.Render(&b, c)
	}
	return b.String(), true
}
