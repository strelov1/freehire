package sources

import (
	"context"
	"reflect"
	"time"

	"golang.org/x/net/html"
)

// nextExit asks for a page again while the site refuses it. It is for a site that challenges most
// of the rotating proxy's addresses and serves the rest: every ask leaves from other ones. A paced
// site hands it the paced getter, so that every ask, and not only the first, waits its turn.
type nextExit struct{ site HTMLResolvedGetter }

// nextExitSitemap is nextExit for a site that refuses its sitemap the same way.
type nextExitSitemap struct {
	nextExit
	sitemap XMLGetter
}

const (
	// nextExitAsks bounds the asks for one page. Of the sites on it the strictest served two asks
	// in five (2026-12-24; the fetch service tries three addresses in each), so all 15 fail for
	// about one page in two thousand. A listing walk needs every page of hundreds.
	nextExitAsks = 15
	// nextExitWindow is how long after the first ask another may still start. A refusal takes
	// seconds, but an address that never answers holds its ask for scraplingHTTPTimeout.
	nextExitWindow = 3 * time.Minute
	// nextExitBudget bounds the whole call: the last ask can also wait out a hold that another
	// page's 429 put on the site. It stays inside the five minutes a run keeps free at its end
	// (startupjobsDeadlineMargin).
	nextExitBudget = nextExitWindow + scraplingHTTPTimeout
)

func (n nextExit) GetHTML(ctx context.Context, url string) (*html.Node, error) {
	root, _, err := n.GetHTMLResolved(ctx, url)
	return root, err
}

func (n nextExit) GetHTMLResolved(ctx context.Context, url string) (root *html.Node, final string, err error) {
	err = askUntilServed(ctx, func(ctx context.Context) (err error) {
		root, final, err = n.site.GetHTMLResolved(ctx, url)
		return err
	})
	return root, final, err
}

func (n nextExitSitemap) GetXML(ctx context.Context, url string, v any) error {
	return askUntilServed(ctx, func(ctx context.Context) error {
		reflect.ValueOf(v).Elem().SetZero() // the decoder appends to what a cut answer left
		return n.sitemap.GetXML(ctx, url, v)
	})
}

// askUntilServed repeats ask while the site refuses it, within nextExit's bounds.
func askUntilServed(ctx context.Context, ask func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, nextExitBudget)
	defer cancel()
	start := time.Now()
	again := func(err error) bool { return isRefusedOrTransient(err) && time.Since(start) < nextExitWindow }
	return retryWhile(ctx, nextExitAsks-1, 0, again, func() error { return ask(ctx) })
}
