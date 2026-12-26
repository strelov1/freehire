package sources

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// secrettelaviv adapts Secret Tel Aviv Jobs (jobs.secrettelaviv.com), the job board of the Secret
// Tel Aviv newsletter: Israeli tech and startup employers, about five new postings a day. It is a
// WPJobBoard site, boardless and an aggregator (the employer is read per posting). See
// providers/secrettelaviv.md for what was measured.
//
// robots.txt is empty. The listing is the board's RSS feed of active jobs, which carries only the
// 50 newest (paging parameters are ignored), so the crawl is a feed read, not a catalogue read:
// each unseen item's posting page buys the body, place and employer from its schema.org
// JobPosting. The site's sitemap lists every posting ever published and is not read. Applying is
// an on-site form, so the posting URL is the apply URL.
//
// Closing: an unseen posting is no evidence of removal (it merely left the newest 50), so the
// adapter is not fullCatalog and declares a sweepGrace; see SweepGrace.
type secrettelaviv struct{ sitemapBoard }

const (
	tlvFeedURL = "https://jobs.secrettelaviv.com/wpjobboard/xml/rss/?filter=active&hide_filled[0]=1"
	// A small WordPress site with no stated limit; a cold run reads at most 50 pages.
	secrettelavivRequestInterval = 2 * time.Second
	secrettelavivMaxNewPerRun    = 60
	// secrettelavivSweepGrace is how long a posting may go unseen before the sweep closes it. At
	// about five new postings a day the feed holds a posting for ~10 days, so the default 48 h
	// would close every live posting two days after it left the feed. A posting page that has
	// expired answers 200 without its JobPosting, but the adapter holds no list of the stored
	// ones to probe, so the window is a bound on a posting's age instead: ~10 days in the feed
	// plus 30 days, in line with WPJobBoard's default 30-day listing.
	secrettelavivSweepGrace = 30 * 24 * time.Hour
)

var secrettelavivJobPath = regexp.MustCompile(`^https://jobs\.secrettelaviv\.com/job/([a-z0-9][a-z0-9-]*)/?$`)

// secrettelavivID returns the posting slug, or "" for any other URL. The slug is the identity
// because the feed shows no id.
func secrettelavivID(loc string) string {
	if m := secrettelavivJobPath.FindStringSubmatch(loc); m != nil {
		return m[1]
	}
	return ""
}

// NewSecretTelAviv builds the adapter over the given client.
func NewSecretTelAviv(c sitemapBoardHTTP) Source {
	b := newSitemapBoard(c, "secrettelaviv", tlvFeedURL, "il", secrettelavivID, secrettelavivRequestInterval, secrettelavivMaxNewPerRun)
	// addressCountry is "0" on every page, so the country is the board's own.
	return secrettelaviv{b}
}

// One board, no per-tenant id.
func (secrettelaviv) Boardless() {}

// Employers post here, each named per posting.
func (secrettelaviv) Aggregator() {}

// SweepGrace: see secrettelavivSweepGrace.
func (secrettelaviv) SweepGrace() time.Duration { return secrettelavivSweepGrace }

type secrettelavivItem struct {
	Link    string `xml:"link"`
	Company string `xml:"company_name"`
}

type secrettelavivFeed struct {
	// Channel is nil for a well-formed body that is not an RSS feed (a block or error page).
	Channel *struct {
		Items []secrettelavivItem `xml:"item"`
	} `xml:"channel"`
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s secrettelaviv) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew refreshes the feed's postings the catalogue has and reads the page of each new one.
func (s secrettelaviv) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	var feed secrettelavivFeed
	if err := s.http.GetXML(ctx, s.sitemapURL, &feed); err != nil {
		return nil, fmt.Errorf("secrettelaviv: feed: %w", err)
	}
	if feed.Channel == nil {
		return nil, fmt.Errorf("secrettelaviv: the response is not an RSS feed")
	}
	if len(feed.Channel.Items) == 0 {
		// A feed with a channel and no item is a board with nothing active.
		return nil, nil
	}
	type item struct{ id, loc, company string }
	var items []item
	listed := map[string]bool{}
	for _, it := range feed.Channel.Items {
		loc := strings.TrimSpace(it.Link)
		id := s.id(loc)
		if id == "" || listed[id] {
			continue
		}
		listed[id] = true
		items = append(items, item{id, loc, strings.TrimSpace(it.Company)})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("secrettelaviv: %d feed items and none links to a posting", len(feed.Channel.Items))
	}
	return hydrateNew(ctx, hydration{Provider: "secrettelaviv", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNew, Workers: sitemapBoardDetailWorkers, MarkUnreadable: true}, items, seen, DetailGate{}, nil,
		func(it item) Job { return Job{ExternalID: it.id, URL: it.loc, Company: it.company} },
		func(it item) any { return it.loc },
		func(ctx context.Context, it item) (Job, bool, error) { return s.detail(ctx, it.loc) })
}
