package sources

import (
	"errors"
	"html"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

var techReferralsPostingURL = regexp.MustCompile(`^https://techreferrals\.in/p/([a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})$`)

type techReferrals struct{ sitemapBoard }

func newTechReferrals(c sitemapBoardHTTP) Source {
	board := newSitemapBoard(
		c,
		"techreferrals",
		"https://techreferrals.in/sitemap.xml",
		"in",
		func(loc string) string { return firstSubmatch(techReferralsPostingURL, loc) },
		time.Second,
		120,
	)
	schemaPosting := board.schemaPosting
	board.parsePosting = func(root *xhtml.Node, loc string) (Job, bool, error) {
		job, ok, err := parseTechReferral(root, loc)
		if errors.Is(err, errNoPosting) {
			return schemaPosting(root, loc)
		}
		return job, ok, err
	}
	return techReferrals{sitemapBoard: board}
}

func (techReferrals) Boardless()  {}
func (techReferrals) Aggregator() {}
func (techReferrals) Social()     {}

func parseTechReferral(root *xhtml.Node, loc string) (Job, bool, error) {
	type referralJSON struct {
		Type          string `json:"@type"`
		URL           string `json:"url"`
		Headline      string `json:"headline"`
		Description   string `json:"description"`
		DatePublished string `json:"datePublished"`
		About         struct {
			Name string `json:"name"`
		} `json:"about"`
	}
	var posting referralJSON
	var heading *xhtml.Node
	kit.Walk(root, func(node *xhtml.Node) bool {
		if node.Type != xhtml.ElementNode {
			return true
		}
		switch {
		case node.Data == "script" && kit.Attr(node, "type") == "application/ld+json":
			var candidate referralJSON
			if json.Unmarshal([]byte(kit.TextContent(node)), &candidate) == nil &&
				candidate.Type == "SocialMediaPosting" && candidate.URL == loc {
				posting = candidate
			}
		case node.Data == "h1" && heading == nil:
			heading = node
		}
		return true
	})
	if posting.Type != "SocialMediaPosting" || posting.URL != loc || strings.TrimSpace(posting.About.Name) == "" {
		return Job{}, false, errNoPosting
	}
	company := strings.TrimSpace(posting.About.Name)
	title := strings.TrimSuffix(strings.TrimSpace(posting.Headline), " at "+company)
	if title == "" && heading != nil {
		title = strings.TrimSuffix(kit.TextContent(heading), " at "+company)
	}
	if title == "" {
		return Job{}, false, errNoPosting
	}
	var city string
	if heading != nil && heading.Parent != nil {
		kit.Walk(heading.Parent, func(node *xhtml.Node) bool {
			if city != "" {
				return false
			}
			if node.Type == xhtml.ElementNode && node.Data == "a" && strings.HasPrefix(kit.Attr(node, "href"), "/city/") {
				city = kit.TextContent(node)
			}
			return true
		})
	}
	return Job{
		Title:             title,
		Company:           company,
		Location:          city,
		Description:       html.EscapeString(strings.TrimSpace(posting.Description)),
		PostedAt:          NotFuture(parseRFC3339OrDate(posting.DatePublished)),
		FallbackCountries: []string{"in"},
	}, true, nil
}
