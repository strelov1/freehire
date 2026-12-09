package sources

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

type employerCareerSite struct {
	listingURL    string
	listingClass  string
	linkClass     string
	bodyClass     string
	locationClass string
}

var employerCareerSites = map[string]employerCareerSite{
	"banuba": {listingURL: "https://www.banuba.com/careers"},
	"hexact": {
		listingURL: "https://hexact.io/careers/", listingClass: "vacancies-section",
		linkClass: "vacancy-box", bodyClass: "vacancy-container",
	},
	"mytona": {
		listingURL: "https://www.mytona.com/careers", bodyClass: "article-content",
	},
	"program-ace": {
		listingURL: "https://program-ace.com/careers/", linkClass: "o-card", bodyClass: "jb-shell",
	},
	"unicsoft": {
		listingURL: "https://unicsoft.com/career/", listingClass: "vacancy-wrap",
		linkClass: "svl", bodyClass: "main-content", locationClass: "categorylist",
	},
}

var employerCareerRoleSlug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type employerCareers struct {
	http HTMLGetter
}

func NewEmployerCareers(c HTMLGetter) Source { return employerCareers{http: c} }

func (employerCareers) Provider() string { return "employercareers" }

func (employerCareers) ValidateBoard(board string) error {
	if _, ok := employerCareerSites[board]; !ok {
		return fmt.Errorf("no employer career site configured for %q", board)
	}
	return nil
}

func (s employerCareers) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	if err := s.ValidateBoard(e.Board); err != nil {
		return nil, err
	}
	site := employerCareerSites[e.Board]
	list, err := s.http.GetHTML(ctx, site.listingURL)
	if err != nil {
		return nil, fmt.Errorf("employercareers: list %s: %w", e.Board, err)
	}

	if e.Board == "banuba" {
		return banubaVacancies(list, site.listingURL, e.Company)
	}

	if site.listingClass != "" {
		list = firstByClass(list, site.listingClass)
		if list == nil {
			return nil, fmt.Errorf("employercareers: vacancies section missing for %s", e.Board)
		}
	}
	base, err := url.Parse(site.listingURL)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimRight(base.Path, "/") + "/"
	base.Path = prefix
	links := make(map[string]string)
	walk(list, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "a" || (site.linkClass != "" && !HasClass(n, site.linkClass)) {
			return true
		}
		u, err := base.Parse(Attr(n, "href"))
		if err != nil || u.User != nil || u.Host != base.Host || u.Scheme != base.Scheme ||
			u.RawQuery != "" || !strings.HasPrefix(u.Path, prefix) {
			return true
		}
		slug := strings.TrimSuffix(strings.TrimPrefix(u.Path, prefix), "/")
		if employerCareerRoleSlug.MatchString(slug) && slug != "apply" {
			u.Fragment = ""
			links[slug] = u.String()
		}
		return true
	})

	var jobs []Job
	answered := 0
	for slug, link := range links {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, err := s.http.GetHTML(ctx, link)
		if err != nil {
			if detailUnreadable(err) {
				jobs = append(jobs, unreadableDetail(slug, link, e.Company))
			}
			continue
		}

		body := firstByClass(page, site.bodyClass)
		title := strings.TrimSpace(metaProperty(page, "og:title"))
		if e.Board != "mytona" {
			title = employerCareerTagText(page, "h1")
		}
		if body == nil || title == "" || strings.TrimSpace(textContent(body)) == "" {
			jobs = append(jobs, unreadableDetail(slug, link, e.Company))
			continue
		}

		location := ""
		if site.locationClass != "" {
			location = employerCareerTagText(firstByClass(page, site.locationClass), "span")
		}
		answered++
		jobs = append(jobs, Job{
			ExternalID: slug, URL: link, Title: title, Company: e.Company,
			Description: sanitizeHTML(innerHTML(body)), Location: location,
			Remote:         isRemote(location),
			CompanyWebsite: base.Scheme + "://" + base.Host,
		})
	}
	if len(links) > 0 && answered == 0 {
		return nil, fmt.Errorf("employercareers: no readable postings among %d links for %s", len(links), e.Board)
	}
	return jobs, nil
}

func employerCareerTagText(root *html.Node, tag string) string {
	if root == nil {
		return ""
	}
	node := firstByTag(root, tag)
	if node == nil {
		return ""
	}
	return strings.TrimSpace(textContent(node))
}

func banubaVacancies(page *html.Node, listingURL, company string) ([]Job, error) {
	section := firstByID(page, "faq")
	if section == nil {
		return nil, fmt.Errorf("employercareers: Banuba vacancies section missing")
	}
	heading := firstByClass(section, "faq__title")
	if heading == nil || textContent(heading) != "Open vacancies" {
		return nil, fmt.Errorf("employercareers: Banuba vacancies section changed")
	}

	var jobs []Job
	walk(section, func(n *html.Node) bool {
		if n.Type != html.ElementNode || !HasClass(n, "faq-item") {
			return true
		}
		titleNode := firstByClass(n, "faq-item__header")
		if titleNode == nil {
			return false
		}
		title, location, _ := strings.Cut(textContent(titleNode), "|")
		title, location = strings.TrimSpace(title), strings.TrimSpace(location)
		slug := normalize.Slug(title)
		if slug == "" {
			return false
		}
		link := listingURL + "#faq"
		body := firstByClass(n, "faq-item__text")
		if body == nil || textContent(body) == "" {
			jobs = append(jobs, unreadableDetail(slug, link, company))
			return false
		}
		jobs = append(jobs, Job{
			ExternalID: slug, URL: link, Title: title, Company: company,
			Location: location, Remote: isRemote(location), Description: sanitizeHTML(innerHTML(body)),
			CompanyWebsite: "https://www.banuba.com",
		})
		return false
	})
	return jobs, nil
}
