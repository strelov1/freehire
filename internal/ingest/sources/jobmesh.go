package sources

import (
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

var jobMeshPostingURL = regexp.MustCompile(`^https://jobmesh\.in/jobs/([a-f0-9]{24})$`)

type jobMesh struct{ sitemapBoard }

func newJobMesh(c sitemapBoardHTTP) Source {
	board := newSitemapBoard(
		c,
		"jobmesh",
		"https://jobmesh.in/sitemap.xml",
		"in",
		func(loc string) string { return firstSubmatch(jobMeshPostingURL, loc) },
		time.Second,
		120,
	)
	board.applicantCountries = true
	board.applyURL = jobMeshApplyURL
	return jobMesh{sitemapBoard: board}
}

func (jobMesh) Boardless()                {}
func (jobMesh) Aggregator()               {}
func (jobMesh) SweepGrace() time.Duration { return 14 * 24 * time.Hour }

func jobMeshApplyURL(root *html.Node) string {
	var target string
	kit.Walk(root, func(node *html.Node) bool {
		if target != "" {
			return false
		}
		if node.Type != html.ElementNode || node.Data != "a" || !strings.HasPrefix(kit.TextContent(node), "Apply at ") {
			return true
		}
		href, err := url.Parse(kit.Attr(node, "href"))
		if err == nil && href.Scheme == "https" && href.Hostname() != "" && href.User == nil {
			target = href.String()
		}
		return true
	})
	return target
}
