package sources

import (
	"bytes"
	"time"

	"github.com/strelov1/freehire/internal/platform/flexjson"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
	xhtml "golang.org/x/net/html"
)

// undutchables adapts undutchables.nl, a Dutch recruitment agency placing foreign-language
// speakers in the Netherlands and Germany: about 60 vacancies, each for a client the agency does
// not name, so the company is the agency itself. It is boardless; the sitemap names the whole
// catalogue. See providers/undutchables.md for what was measured.
//
// robots.txt disallows only /vendor/, /cache/, the filtered /vacancies?* lists and
// /search-results. Each /vacancies/<slug> page carries a schema.org JobPosting.
type undutchables struct{ sitemapBoard }

const (
	undutchablesSitemapURL = "https://undutchables.nl/sitemaps-1-section-vacancies-1-sitemap.xml"
	// A small agency site with no stated limit: one request every two seconds reads the whole
	// catalogue in about two minutes.
	undutchablesRequestInterval = 2 * time.Second
	undutchablesMaxNewPerRun    = 200
)

var undutchablesVacancyPath = regexp.MustCompile(`^https://undutchables\.nl/vacancies/([a-z0-9][a-z0-9-]*)/?$`)

// undutchablesID returns the vacancy slug, or "" for any other sitemap entry. The sitemap shows
// no id, so the slug is the identity.
func undutchablesID(loc string) string {
	if m := undutchablesVacancyPath.FindStringSubmatch(loc); m != nil {
		return m[1]
	}
	return ""
}

// NewUndutchables builds the adapter over the given client.
func NewUndutchables(c sitemapBoardHTTP) Source {
	b := newSitemapBoard(c, "undutchables", undutchablesSitemapURL, "nl", undutchablesID, undutchablesRequestInterval, undutchablesMaxNewPerRun)
	b.readPosting = undutchablesPosting
	b.parsePosted = undutchablesPosted
	return undutchables{b}
}

// undutchablesPosted reads the site's "13-11-2026" datePosted (day first, which no shared parser
// takes), and falls back to the shared formats.
func undutchablesPosted(raw string) *time.Time {
	if t := parseLayout("02-01-2006", raw); t != nil {
		return t
	}
	return parseRFC3339OrDate(raw)
}

// undutchablesDescriptionEnd closes the description value: the next key of the template.
var undutchablesDescriptionEnd = regexp.MustCompile(`",\s*"datePosted"`)

// undutchablesPosting decodes the page's JobPosting. The site writes the description as an HTML
// string without escaping its quotes, so a vacancy whose body carries an attribute
// (`<li data-list-item-id="...">`) is invalid JSON and the shared decoder drops it (6 of the 8
// pages sampled on 2026-12-17). When the shared decoder fails, the description is cut out between
// its key and the datePosted key that follows and the quotes inside it are escaped.
func undutchablesPosting(root *xhtml.Node, p *sitemapBoardPosting) bool {
	if ldJobPosting(root, p) {
		return true
	}
	found := false
	walk(root, func(n *xhtml.Node) bool {
		if found {
			return false
		}
		if n.Type != xhtml.ElementNode || n.Data != "script" || Attr(n, "type") != "application/ld+json" {
			return true
		}
		if repaired, ok := undutchablesRepair([]byte(nodeText(n))); ok {
			var try sitemapBoardPosting
			if msg, ok := jobPostingNode(flexjson.SanitizeControlChars(repaired)); ok && json.Unmarshal(msg, &try) == nil {
				*p, found = try, true
			}
		}
		return !found
	})
	return found
}

var undutchablesDescriptionKey = regexp.MustCompile(`"description"\s*:\s*"`)

// undutchablesRepair returns raw with the quotes inside the description value escaped.
func undutchablesRepair(raw []byte) ([]byte, bool) {
	start := undutchablesDescriptionKey.FindIndex(raw)
	if start == nil {
		return nil, false
	}
	end := undutchablesDescriptionEnd.FindIndex(raw[start[1]:])
	if end == nil {
		return nil, false
	}
	body := raw[start[1] : start[1]+end[0]]
	var out bytes.Buffer
	out.Write(raw[:start[1]])
	for i := 0; i < len(body); i++ {
		switch {
		case body[i] == '\\' && i+1 < len(body):
			out.WriteByte(body[i])
			i++
			out.WriteByte(body[i])
		case body[i] == '"':
			out.WriteString(`\"`)
		default:
			out.WriteByte(body[i])
		}
	}
	out.Write(raw[start[1]+end[0]:])
	return out.Bytes(), true
}

// One agency, no per-tenant id.
func (undutchables) Boardless() {}

// fullCatalog: the sitemap names every vacancy and a run reads each; a vacancy it drops (or whose
// page is gone) is closed by source. A sitemap that fails or names nothing fails the run.
func (undutchables) FullCatalog() {}
