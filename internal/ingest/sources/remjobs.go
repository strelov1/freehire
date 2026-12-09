package sources

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

const remJobsOrigin = "https://www.remjobs.works"

var remJobsPostingPath = regexp.MustCompile(`^/job/[a-z0-9-]+/[a-z0-9-]+-([a-f0-9]{16})$`)

type remJobs struct{ http HTMLGetter }

func (remJobs) Provider() string          { return "remjobs" }
func (remJobs) Boardless()                {}
func (remJobs) Aggregator()               {}
func (remJobs) SweepGrace() time.Duration { return 14 * 24 * time.Hour }

func (s remJobs) Fetch(ctx context.Context, _ CompanyEntry) ([]Job, error) {
	var jobs []Job
	seen := make(map[string]bool)
	for _, path := range []string{
		"/jobs/remote",
		"/jobs/remote/worldwide",
		"/jobs/remote/worldwide/software-engineering",
		"/jobs/remote/worldwide/devops-infrastructure",
		"/jobs/remote/worldwide/ai-machine-learning",
		"/jobs/remote/worldwide/data",
		"/jobs/remote/worldwide/product",
	} {
		root, err := s.http.GetHTML(ctx, remJobsOrigin+path)
		if err != nil {
			return nil, fmt.Errorf("remjobs %s: %w", path, err)
		}
		page := parseRemJobs(root)
		if len(page) == 0 {
			return nil, fmt.Errorf("remjobs %s: no public vacancy cards", path)
		}
		for _, job := range page {
			if !seen[job.ExternalID] {
				jobs = append(jobs, job)
				seen[job.ExternalID] = true
			}
		}
	}
	return jobs, nil
}

func parseRemJobs(root *xhtml.Node) []Job {
	jobs := []Job{}
	kit.Walk(root, func(node *xhtml.Node) bool {
		if node.Type == xhtml.ElementNode && node.Data == "li" {
			if job, ok := parseRemJobsCard(node); ok {
				jobs = append(jobs, job)
				return false
			}
		}
		return true
	})
	return jobs
}

func parseRemJobsCard(card *xhtml.Node) (Job, bool) {
	var heading, link, location *xhtml.Node
	var company string
	var labels []string
	var postedAt *time.Time
	kit.Walk(card, func(node *xhtml.Node) bool {
		if node.Type != xhtml.ElementNode {
			return true
		}
		switch node.Data {
		case "h3":
			heading = node
		case "a":
			if heading != nil && node.Parent == heading && remJobsPostingPath.MatchString(kit.Attr(node, "href")) {
				link = node
			}
		case "p":
			if link != nil && company == "" {
				company = kit.TextContent(node)
			}
		case "span":
			if slices.Contains(strings.Fields(kit.Attr(node, "class")), "bg-chip") {
				if label := kit.TextContent(node); label != "" {
					labels = append(labels, label)
				}
			}
		case "time":
			if link != nil && node.Parent != nil {
				postedAt = NotFuture(parseRFC3339OrDate(kit.Attr(node, "datetime")))
				location = node.Parent
			}
		}
		return true
	})
	if link == nil || location == nil || company == "" {
		return Job{}, false
	}
	title := kit.TextContent(link)
	if title == "" {
		return Job{}, false
	}
	var place strings.Builder
	for node := location.FirstChild; node != nil && node.Type == xhtml.TextNode; node = node.NextSibling {
		place.WriteString(node.Data)
	}
	path := kit.Attr(link, "href")
	workLocation := strings.TrimSpace(place.String())
	preview := strings.Join(append([]string{title + " at " + company, workLocation}, labels...), " · ")
	return Job{
		ExternalID:  firstSubmatch(remJobsPostingPath, path),
		URL:         remJobsOrigin + path,
		Title:       title,
		Company:     company,
		Location:    workLocation,
		Description: "<p>" + html.EscapeString(preview) + "</p>",
		Remote:      true,
		WorkMode:    "remote",
		PostedAt:    postedAt,
	}, true
}
