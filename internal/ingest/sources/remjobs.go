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
	listed := make(map[string]int) // the posting's index in jobs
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
		if !slices.ContainsFunc(page, func(job Job) bool { return !job.Unreadable }) {
			return nil, fmt.Errorf("remjobs %s: no readable vacancy cards", path)
		}
		for _, job := range page {
			if i, ok := listed[job.ExternalID]; !ok {
				listed[job.ExternalID] = len(jobs)
				jobs = append(jobs, job)
			} else if jobs[i].Unreadable {
				jobs[i] = job // the hubs overlap, and this one may show the card whole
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

// parseRemJobsCard reads one vacancy card. One without a title, a company or a place is reported
// unreadable, so a changed card layout fails the crawl instead of storing postings nobody finds by
// country, and does not close the postings it still names.
func parseRemJobsCard(card *xhtml.Node) (Job, bool) {
	var heading, link *xhtml.Node
	var company, place string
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
			if link != nil && company == "" && node.FirstChild != nil {
				company = kit.TextContent(node.FirstChild) // the industry may follow
			}
		case "span":
			if slices.Contains(strings.Fields(kit.Attr(node, "class")), "bg-chip") {
				if label := kit.TextContent(node); label != "" {
					labels = append(labels, label)
				}
			}
		case "time":
			if link != nil && node.Parent != nil && node.Parent.PrevSibling != nil {
				postedAt = NotFuture(parseRFC3339OrDate(kit.Attr(node, "datetime")))
				place = strings.TrimSpace(kit.Attr(node.Parent.PrevSibling, "title"))
			}
		}
		return true
	})
	if link == nil {
		return Job{}, false
	}
	path := kit.Attr(link, "href")
	externalID := firstSubmatch(remJobsPostingPath, path)
	title := kit.TextContent(link)
	if title == "" || company == "" || place == "" {
		return unreadableDetail(externalID, remJobsOrigin+path, company), true
	}
	preview := strings.Join(append([]string{title + " at " + company, place}, labels...), " · ")
	return Job{
		ExternalID:  externalID,
		URL:         remJobsOrigin + path,
		Title:       title,
		Company:     company,
		Location:    place,
		Description: "<p>" + html.EscapeString(preview) + "</p>",
		Remote:      true,
		WorkMode:    "remote",
		PostedAt:    postedAt,
	}, true
}
