package sources

import (
	"context"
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
		return nil, nil
	}

	var jobs []Job
	answered := 0
	for path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		posting, err := s.http.GetHTML(ctx, staffAMOrigin+path)
		if err != nil {
			continue
		}
		var p staffAMPosting
		if !ldJobPosting(posting, &p) {
			continue
		}
		answered++
		if !p.belongsTo(e.Board) || strings.TrimSpace(p.Title) == "" {
			continue
		}
		deadline := parseRFC3339OrDate(p.ValidThrough)
		if deadline != nil && deadline.Before(time.Now()) {
			continue
		}
		body := p.Description
		if content := firstByClass(posting, "jv-body"); content != nil {
			body = innerHTML(content)
		}
		if strings.TrimSpace(body) == "" {
			continue
		}
		jobs = append(jobs, Job{
			ExternalID:          strings.TrimPrefix(path, "/en/jobs/"),
			URL:                 staffAMOrigin + path,
			Title:               strings.TrimSpace(p.Title),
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
		return nil, fmt.Errorf("staffam: no readable JobPosting in %d listed jobs for %s", len(paths), e.Board)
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

func (p staffAMPosting) belongsTo(board string) bool {
	homepage := strings.TrimSuffix(p.HiringOrganization.SameAs, "/")
	return homepage == staffAMOrigin+"/company/"+board || homepage == staffAMOrigin+"/en/company/"+board
}
