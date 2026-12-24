package sources

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// pageup adapts PageUp People career sites, a multi-tenant ATS. The board is the tenant's numeric
// institution id on careers.pageuppeople.com.
//
// A portal's RSS feed is one unpaginated document with every open posting and its full body, and
// it is served keylessly even where the career site itself has moved to the employer's own
// WAF-guarded domain or answers 404. The feed does not say which portal the tenant uses, where its
// postings are read or how many there are, so a crawl asks the search page first.
type pageup struct {
	http pageupHTTP
}

// pageupHTTP is the transport PageUp needs. Its JSON getter must not follow redirects: where the
// search page points is part of the answer (see site).
type pageupHTTP interface {
	HeaderJSONGetter
	XMLGetter
}

// NewPageUp builds the PageUp adapter over an HTTP client that does not follow redirects.
func NewPageUp(c pageupHTTP) Source { return pageup{http: c} }

// NewPageUpClient builds that client. It waits past the standard 15s timeout, because the largest
// feed (board 873) is 40 MB and took 15.5 s from the crawl host.
func NewPageUpClient() *Client {
	c, _ := withoutRedirects(NewLongTimeoutClient()).(*Client)
	return c
}

func (pageup) Provider() string { return "pageup" }

// fullBoardListing: the feed is one unpaginated document, checked against the search page's count
// where it states one.
func (pageup) FullBoardListing() {}

const (
	pageupHost = "careers.pageuppeople.com"
	// pageupMaxHops bounds the search page's redirect chain. A tenant takes one hop to its portal
	// and one more to its own domain; board 100 redirects to itself.
	pageupMaxHops = 3
)

// pageupXHR is the header the search page needs to answer with JSON instead of the HTML page.
var pageupXHR = map[string]string{"X-Requested-With": "XMLHttpRequest"}

var (
	// pageupPortalRe reads "<portal>/<locale>" from the part of a search page's path after the
	// board, cw/en-us/search.
	pageupPortalRe = regexp.MustCompile(`^([a-z]+/[a-z-]+)/search`)
	// pageupDomainPortalRe reads it from the employer's own domain, /nmh/en-us. Nearly every
	// tenant redirects to the domain's root instead.
	pageupDomainPortalRe = regexp.MustCompile(`^/([a-z]+/[a-z]{2}(?:-[a-z]{2})?)/?$`)
	// pageupJobRe reads the numeric job id from an item's link, /873/cw/en-us/job/564868.
	pageupJobRe = regexp.MustCompile(`/job/(\d+)`)
)

// pageupItem is one open posting. The unnamespaced description is a short teaser, so only the
// job-namespace one is read.
type pageupItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"http://pageuppeople.com/ description"`
	ApplyLink   string `xml:"http://pageuppeople.com/ applyLink"`
	ClosingDate string `xml:"http://pageuppeople.com/ closingDate"`
	Location    string `xml:"http://pageuppeople.com/ location"`
	WorkType    string `xml:"http://pageuppeople.com/ workType"`
}

func (p pageup) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	site, err := p.site(ctx, e.Board)
	if err != nil {
		return nil, fmt.Errorf("pageup: search %s: %w", e.Board, err)
	}
	items, err := p.feed(ctx, e.Board, site)
	if err != nil {
		return nil, fmt.Errorf("pageup: feed %s: %w", e.Board, err)
	}
	// The sweep closes what a crawl leaves out, so an unreadable item fails the board, and so does
	// a feed with fewer postings than the search page counts.
	jobs := make([]Job, 0, len(items))
	ids := make(map[string]bool, len(items))
	for _, it := range items {
		job, ok := it.toJob(e.Company, site)
		if !ok {
			return nil, fmt.Errorf("pageup: feed %s: unreadable item %q", e.Board, it.Link)
		}
		jobs = append(jobs, job)
		ids[job.ExternalID] = true
	}
	if site.listed != nil && len(ids) < *site.listed {
		return nil, fmt.Errorf("pageup: incomplete feed %s: read %d of %d", e.Board, len(ids), *site.listed)
	}
	return jobs, nil
}

// pageupSite is what the search page says about a tenant.
type pageupSite struct {
	// portal is the "<portal>/<locale>" path the tenant's feed is under.
	portal string
	// listed is the number of open postings the search page states; nil when it states none.
	listed *int
	// domain is the employer's own host once the career site has moved there. It answers behind a
	// WAF, but still sends /cw/en/job/<id> on to the posting.
	domain string
	// formOnly marks a tenant whose career site answers 404 (NSW agencies, which publish on the
	// state's own board): its posting pages are gone too, and only the application form opens.
	formOnly bool
}

// site asks the search page where the tenant's postings are: it answers with the default portal's
// count, or redirects to the tenant's own portal, its own domain, or both in turn.
func (p pageup) site(ctx context.Context, board string) (pageupSite, error) {
	site := pageupSite{portal: "cw/en"}
	next := fmt.Sprintf("https://%s/%s/%s/search/?page-items=1", pageupHost, board, site.portal)
	for range pageupMaxHops {
		var page struct {
			Count *int `json:"count"`
		}
		err := p.http.GetJSONWithHeaders(ctx, next, pageupXHR, &page)
		if err == nil {
			site.listed = page.Count
			return site, nil
		}
		var answer *StatusError
		if !errors.As(err, &answer) {
			return site, err
		}
		if answer.Code == http.StatusNotFound {
			site.formOnly = true
			return site, nil
		}
		to, parseErr := url.Parse(answer.Location)
		if answer.Location == "" || parseErr != nil {
			return site, err
		}
		if to.Host != pageupHost {
			site.domain = to.Host
			if m := pageupDomainPortalRe.FindStringSubmatch(to.Path); m != nil {
				site.portal = m[1]
			}
			return site, nil
		}
		path, own := strings.CutPrefix(to.Path, "/"+board+"/")
		m := pageupPortalRe.FindStringSubmatch(path)
		if !own || m == nil {
			return site, fmt.Errorf("redirected to %s", answer.Location)
		}
		site.portal, next = m[1], answer.Location
	}
	return site, fmt.Errorf("still redirecting after %d requests, to %s", pageupMaxHops, next)
}

// feed reads the portal's RSS document.
func (p pageup) feed(ctx context.Context, board string, site pageupSite) ([]pageupItem, error) {
	// XMLName is checked, so an answer that is not the feed is an error, not an empty board.
	var doc struct {
		XMLName xml.Name     `xml:"rss"`
		Items   []pageupItem `xml:"channel>item"`
	}
	err := p.http.GetXML(ctx, fmt.Sprintf("https://%s/%s/%s/rss", pageupHost, board, site.portal), &doc)
	// A missing feed says the tenant is gone only where its search page is missing too.
	var answer *StatusError
	if site.formOnly && errors.As(err, &answer) && answer.Code == http.StatusNotFound {
		return nil, ErrBoardGone
	}
	return doc.Items, err
}

func (it pageupItem) toJob(company string, site pageupSite) (Job, bool) {
	link := strings.TrimSpace(it.Link)
	id := pageupJobRe.FindStringSubmatch(link)
	title := strings.TrimSpace(it.Title)
	if id == nil || title == "" {
		return Job{}, false
	}
	switch {
	case site.domain != "":
		link = "https://" + site.domain + "/cw/en/job/" + id[1]
	case site.formOnly:
		if link = strings.TrimSpace(it.ApplyLink); link == "" {
			return Job{}, false
		}
	}
	return Job{
		ExternalID:          id[1],
		URL:                 link,
		Title:               title,
		Company:             company,
		Location:            pageupLocation(it.Location),
		Description:         sanitizeHTML(it.Description),
		PostedAt:            parsePubDate(strings.TrimSpace(it.PubDate)),
		ApplicationDeadline: pageupDeadline(it.ClosingDate),
		EmploymentType:      pageupEmploymentType(it.WorkType),
	}, true
}

// pageupLocation renders the feed's place list. Entries are separated by a comma with no space
// after it, so a name keeps its own ", ", and a nested place is written "VIC|Northern Suburbs".
func pageupLocation(raw string) string {
	const inName = "\x00"
	places := strings.Split(strings.ReplaceAll(raw, ", ", inName), ",")
	for i, place := range places {
		if parent, child, nested := strings.Cut(place, "|"); nested {
			place = child + ", " + parent
		}
		places[i] = strings.TrimSpace(strings.ReplaceAll(place, inName, ", "))
	}
	return strings.Join(places, "; ")
}

// pageupDeadline reads the closing date, "Sat, 16 Jan 2027 12:55:00 GMT"; empty when the employer
// set none.
func pageupDeadline(s string) *time.Time {
	t, err := time.Parse(time.RFC1123, strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

// pageupEmploymentType reads the work type, a label each tenant words itself ("Staff Full-Time",
// "Permanent - Part Time", "Casual"). A label that names both hours, or none of these words,
// leaves the field to the pipeline's dictionaries.
func pageupEmploymentType(label string) string {
	label = strings.ReplaceAll(strings.ToLower(label), "-", " ")
	names := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(label, w) {
				return true
			}
		}
		return false
	}
	full, part := names("full time", "fulltime"), names("part time", "parttime")
	switch {
	case full && part:
		return ""
	case full:
		return "full_time"
	case part:
		return "part_time"
	case names("casual", "temporary", "fixed term", "contract"):
		return "contract"
	case names("internship"):
		return "internship"
	default:
		return ""
	}
}
