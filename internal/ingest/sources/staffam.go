package sources

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

const staffAMOrigin = "https://staff.am"

var (
	staffAMCompanySlug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	staffAMPostingPath = regexp.MustCompile(`^/en/jobs/[a-z0-9-]+/[a-z0-9-]+$`)
)

type staffAM struct {
	http HTMLGetter
}

func NewStaffAM(c HTMLGetter) Source { return staffAM{http: c} }

func (staffAM) Provider() string { return "staffam" }

func (staffAM) Aggregator() {}

func (staffAM) ValidateBoard(board string) error {
	if !staffAMCompanySlug.MatchString(board) {
		return fmt.Errorf("expected a Staff.am company slug")
	}
	return nil
}

func (s staffAM) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	if err := s.ValidateBoard(e.Board); err != nil {
		return nil, err
	}
	root, err := s.http.GetHTML(ctx, staffAMOrigin+"/en/company/"+e.Board)
	if err != nil {
		return nil, fmt.Errorf("staffam: listing %s: %w", e.Board, err)
	}

	paths := make(map[string]struct{})
	walk(root, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "a" && hasClass(n, "jc-cover") {
			path := Attr(n, "href")
			if staffAMPostingPath.MatchString(path) {
				paths[path] = struct{}{}
			}
		}
		return true
	})
	if len(paths) == 0 {
		empty := firstByClass(root, "co-empty-text")
		if empty == nil || textContent(empty) != "No active jobs" ||
			!staffAMCompanyMatches(metaProperty(root, "og:url"), e.Board) {
			return nil, fmt.Errorf("staffam: no job cards or confirmed empty list for %s", e.Board)
		}
		return nil, nil
	}

	var jobs []Job
	var detailErrors []error
	answered := 0
	for path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		link := staffAMOrigin + path
		id := strings.TrimPrefix(path, "/en/jobs/")
		posting, err := s.http.GetHTML(ctx, link)
		if err != nil {
			if detailUnreadable(err) {
				detailErrors = append(detailErrors, err)
				jobs = append(jobs, unreadableDetail(id, link, e.Company))
			} else {
				answered++
			}
			continue
		}
		var p staffAMPosting
		if !ldJobPosting(posting, &p) || p.HiringOrganization.SameAs == "" {
			jobs = append(jobs, unreadableDetail(id, link, e.Company))
			continue
		}
		deadline := parseRFC3339OrDate(p.ValidThrough)
		if !staffAMCompanyMatches(p.HiringOrganization.SameAs, e.Board) || (deadline != nil && deadline.Before(time.Now())) {
			answered++
			continue
		}
		body := p.Description
		if content := firstByClass(posting, "jv-body"); content != nil {
			body = innerHTML(content)
		}
		title := strings.TrimSpace(p.Title)
		if title == "" || strings.TrimSpace(body) == "" {
			jobs = append(jobs, unreadableDetail(id, link, e.Company))
			continue
		}
		answered++
		jobs = append(jobs, Job{
			ExternalID:          id,
			URL:                 link,
			Title:               title,
			Company:             e.Company,
			Description:         sanitizeHTML(body),
			Location:            p.JobLocation.Address.Location(),
			Countries:           countriesFromCodes([]string{p.JobLocation.Address.AddressCountry}),
			EmploymentType:      schemaEmploymentType(p.EmploymentType),
			PostedAt:            parseRFC3339OrDate(p.DatePosted),
			ApplicationDeadline: deadline,
		})
	}
	if answered == 0 {
		if cause := errors.Join(detailErrors...); cause != nil {
			return nil, fmt.Errorf("staffam: no definitive detail responses for %s: %w", e.Board, cause)
		}
		return nil, fmt.Errorf("staffam: no definitive detail responses for %d listed jobs for %s", len(paths), e.Board)
	}
	return jobs, nil
}

type staffAMPosting struct {
	Title              string      `json:"title"`
	Description        string      `json:"description"`
	DatePosted         string      `json:"datePosted"`
	ValidThrough       string      `json:"validThrough"`
	EmploymentType     string      `json:"employmentType"`
	JobLocation        schemaPlace `json:"jobLocation"`
	HiringOrganization struct {
		SameAs string `json:"sameAs"`
	} `json:"hiringOrganization"`
}

func staffAMCompanyMatches(rawURL, board string) bool {
	homepage := strings.TrimSuffix(rawURL, "/")
	return homepage == staffAMOrigin+"/company/"+board || homepage == staffAMOrigin+"/en/company/"+board
}
