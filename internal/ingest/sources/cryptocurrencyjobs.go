package sources

import (
	"context"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	xhtml "golang.org/x/net/html"
)

// cryptocurrencyjobs adapts cryptocurrencyjobs.co, a Web3/crypto-niche jobs board. Boardless
// (one public RSS feed, no per-tenant board) and multi-company, so it stays in the source
// facet and takes each posting's company from the feed.
//
// The feed's <description> is only the opening blurb, not the body — so each item gets a per-posting detail fetch for
// its page's schema.org JobPosting ld+json, same as breezy/teamtailor. A failed or
// description-less detail fetch falls back to the feed's short blurb rather than dropping the
// posting, since unlike breezy's listing (which carries nothing) the feed already gives a
// non-empty description.
//
// The board is mostly but not entirely remote: a posting the board restricts to one office (e.g.
// "Product Designer (New York only)", whose page reads "This role requires working full-time from our
// New York City office") gets that city appended to its title as "(<City> only)", with no "remote"
// wording in the feed's blurb — unlike a geo-restricted remote posting, which this board phrases as
// e.g. "100% remote ... anywhere in Europe".
// cryptocurrencyjobsOnsiteTitle strips that suffix and treats it as an onsite location instead
// of defaulting every posting to remote.
//
// The feed is fetched via GetText rather than GetXML and decoded leniently (Strict=false),
// same as the nodesk adapter: this board runs the same underlying feed generator (identical
// "Role at Company" / plain-text-description / guid-equals-link shape, same host family as
// nodesk.co), which is known to embed raw named entities such as "&rsquo;" outside CDATA —
// invalid XML that the strict decoder rejects. html.UnescapeString then resolves whatever the
// lenient decode left as literal entity text.
type cryptocurrencyjobs struct {
	http HTMLTextGetter
}

const cryptocurrencyjobsFeedURL = "https://cryptocurrencyjobs.co/index.xml"

// cryptocurrencyjobsOnsiteTitle matches the board's "(<City> only)" title suffix that marks a
// posting restricted to one office, e.g. "Product Designer (New York only)" -> "New York".
var cryptocurrencyjobsOnsiteTitle = regexp.MustCompile(`\s*\(([^()]+?)\s+only\)\s*$`)

// NewCryptocurrencyJobs builds the Cryptocurrency Jobs adapter over the given HTTP client.
func NewCryptocurrencyJobs(c HTMLTextGetter) Source { return cryptocurrencyjobs{http: c} }

func (cryptocurrencyjobs) Provider() string { return "cryptocurrencyjobs" }

func (cryptocurrencyjobs) Boardless() {}

func (cryptocurrencyjobs) Aggregator() {}

func (s cryptocurrencyjobs) Fetch(ctx context.Context, _ CompanyEntry) ([]Job, error) {
	jobs, err := fetchBlurbFeed(ctx, s.http, cryptocurrencyjobsFeedURL, cryptocurrencyjobsJob)
	if err != nil {
		return nil, fmt.Errorf("cryptocurrencyjobs: %w", err)
	}
	return jobs, nil
}

// blurbFeedItem is one RSS <item> of the feed generator nodesk and cryptocurrencyjobs both run: the
// title is "Role at Company", description is the plain-text body, and guid is the native posting id
// (same value as link).
type blurbFeedItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

// fetchBlurbFeed reads that feed leniently, maps each item with toJob and hydrates it from its page.
func fetchBlurbFeed(ctx context.Context, c HTMLTextGetter, feedURL string, toJob func(blurbFeedItem) (Job, bool)) ([]Job, error) {
	raw, err := c.GetText(ctx, feedURL)
	if err != nil {
		return nil, fmt.Errorf("feed: %w", err)
	}
	var feed struct {
		Channel struct {
			Items []blurbFeedItem `xml:"item"`
		} `xml:"channel"`
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	dec.Strict = false
	if err := dec.Decode(&feed); err != nil {
		return nil, fmt.Errorf("feed: %w", err)
	}
	return fetchDetails(feed.Channel.Items, defaultDetailWorkers, func(it blurbFeedItem) (Job, bool) {
		job, ok := toJob(it)
		if !ok {
			return Job{}, false
		}
		return blurbFeedDetail(ctx, c, it.Link, job), true
	}), nil
}

// blurbFeedDetail takes the full description from the posting's page. A failed fetch, or a page
// without JobPosting ld+json, leaves the feed's blurb toJob already set.
func blurbFeedDetail(ctx context.Context, c HTMLGetter, link string, job Job) Job {
	root, err := c.GetHTML(ctx, link)
	if err != nil {
		return job
	}
	var p struct {
		Description  string `json:"description"`
		ValidThrough string `json:"validThrough"`
	}
	if ldJobPosting(root, &p) {
		if p.Description != "" {
			job.Description = sanitizeHTML(xhtml.UnescapeString(p.Description))
		}
		// An expired posting stays up under 200 and leaves the newest-items feed long before,
		// so its stated deadline is what closes it.
		job.ApplicationDeadline = helloworkDeadline(p.ValidThrough)
	}
	return job
}

// cryptocurrencyjobsJob maps an RSS item to a Job, returning ok=false for an unusable item (no
// guid to key on, or no " at " split which would leave the company empty and break the slug).
func cryptocurrencyjobsJob(it blurbFeedItem) (Job, bool) {
	title, company, ok := strings.Cut(it.Title, " at ")
	if it.GUID == "" || !ok || company == "" {
		return Job{}, false
	}
	title = strings.TrimSpace(title)

	location, remote, workMode := "Remote", true, "remote"
	if m := cryptocurrencyjobsOnsiteTitle.FindStringSubmatch(title); m != nil {
		location, remote, workMode = m[1], false, "onsite"
		title = strings.TrimSuffix(title, m[0])
	}

	return Job{
		ExternalID:  it.GUID,
		URL:         it.Link,
		Title:       xhtml.UnescapeString(title),
		Company:     xhtml.UnescapeString(strings.TrimSpace(company)),
		Location:    location,
		Description: sanitizeHTML(xhtml.UnescapeString(it.Description)),
		Remote:      remote,
		WorkMode:    workMode,
		PostedAt:    parseLayout(time.RFC1123Z, it.PubDate),
	}, true
}
