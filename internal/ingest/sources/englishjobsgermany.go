package sources

import (
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

const (
	englishJobsGermanySitemapURL      = "https://englishjobsgermany.com/sitemap.xml"
	englishJobsGermanyRequestInterval = time.Second
	englishJobsGermanyMaxNewPerRun    = 120
)

var englishJobsGermanyPostingURL = regexp.MustCompile(
	`^https://englishjobsgermany\.com/jobs/([a-f0-9]{24})$`,
)

type englishJobsGermany struct{ sitemapBoard }

func NewEnglishJobsGermany(c sitemapBoardHTTP) Source {
	return englishJobsGermany{sitemapBoard: newSitemapBoard(
		c,
		"englishjobsgermany",
		englishJobsGermanySitemapURL,
		"de",
		englishJobsGermanyID,
		englishJobsGermanyRequestInterval,
		englishJobsGermanyMaxNewPerRun,
	)}
}

func (englishJobsGermany) Boardless()  {}
func (englishJobsGermany) Aggregator() {}

func englishJobsGermanyID(loc string) string {
	if match := englishJobsGermanyPostingURL.FindStringSubmatch(loc); match != nil {
		return match[1]
	}
	return ""
}
