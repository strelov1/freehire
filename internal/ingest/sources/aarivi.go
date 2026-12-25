package sources

import (
	"html"
	"strconv"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

var aariviPostingURL = regexp.MustCompile(`^https://aarivi\.com/job/[a-z0-9-]+-([a-f0-9]{10})$`)

type aarivi struct{ sitemapBoard }

func newAarivi(c sitemapBoardHTTP) Source {
	board := newSitemapBoard(
		c,
		"aarivi",
		"https://aarivi.com/sitemaps/jobs-1.xml",
		"",
		func(loc string) string { return firstSubmatch(aariviPostingURL, loc) },
		time.Second,
		120,
	)
	board.parsePosting = parseAariviPosting
	return aarivi{sitemapBoard: board}
}

func (aarivi) Boardless()                {}
func (aarivi) Aggregator()               {}
func (aarivi) SweepGrace() time.Duration { return 14 * 24 * time.Hour }

func parseAariviPosting(root *xhtml.Node, loc string) (Job, bool, error) {
	var page struct {
		Kind string `json:"kind"`
		Job  struct {
			Code       string `json:"code"`
			Title      string `json:"title"`
			Company    string `json:"company"`
			Location   string `json:"location"`
			Country    string `json:"country"`
			Overview   string `json:"overview"`
			WorkMode   string `json:"workMode"`
			Employment string `json:"employment"`
			PostedAt   int64  `json:"postedAt"`
			Closed     bool   `json:"closed"`
		} `json:"job"`
	}

	var payload string
	kit.Walk(root, func(node *xhtml.Node) bool {
		if payload != "" {
			return false
		}
		if node.Type == xhtml.ElementNode && node.Data == "script" && kit.Attr(node, "id") == "__PUBLIC_PAGE__" {
			payload = kit.TextContent(node)
		}
		return true
	})
	if json.Unmarshal([]byte(payload), &page) != nil || page.Kind != "job" || page.Job.Code != firstSubmatch(aariviPostingURL, loc) {
		return Job{}, false, errNoPosting
	}
	posting := page.Job
	if posting.Closed {
		return Job{}, false, nil
	}
	if strings.TrimSpace(posting.Title) == "" || strings.TrimSpace(posting.Company) == "" {
		return Job{}, false, errNoPosting
	}

	job := Job{
		Title:          strings.TrimSpace(posting.Title),
		Company:        strings.TrimSpace(posting.Company),
		Location:       strings.TrimSpace(posting.Location),
		Countries:      countriesFromCodes([]string{posting.Country}),
		Description:    html.EscapeString(strings.TrimSpace(posting.Overview)),
		EmploymentType: schemaEmploymentRaw(json.RawMessage(strconv.Quote(posting.Employment))),
	}
	if posting.PostedAt > 0 {
		date := time.UnixMilli(posting.PostedAt).UTC()
		job.PostedAt = NotFuture(&date)
	}
	switch strings.ToLower(strings.TrimSpace(posting.WorkMode)) {
	case "remote":
		job.WorkMode, job.Remote = "remote", true
	case "hybrid":
		job.WorkMode = "hybrid"
	case "on-site", "onsite", "on site":
		job.WorkMode = "onsite"
	}
	return job, true, nil
}
