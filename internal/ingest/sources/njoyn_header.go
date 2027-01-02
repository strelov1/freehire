package sources

import (
	"strings"
	"time"

	"golang.org/x/net/html"
)

// njoynHeaderPosting fills ld from the header above a posting's text, on a site whose pages carry no
// JobPosting (the City of Vaughan's). It reports whether the header names the posting: the page of a
// removed one has no header.
func njoynHeaderPosting(content *html.Node, id string, ld *njoynPosting) bool {
	header, label := map[string]string{}, ""
	walk(content, func(n *html.Node) bool {
		switch {
		case HasClass(n, "tombstonelabel"):
			label = strings.TrimSpace(textContent(n))
		case HasClass(n, "tombstonevalue"):
			header[label] = strings.TrimSpace(textContent(n))
		}
		return true
	})
	if header["Job Number:"] != id || header["Job Title:"] == "" {
		return false
	}
	day := func(label string) string {
		d, err := time.Parse("January 2, 2006", header[label])
		if err != nil {
			return "" // a standing invitation to apply states no dates
		}
		return d.Format(time.DateOnly)
	}
	*ld = njoynPosting{Title: header["Job Title:"], DatePosted: day("Date Posted:"), ValidThrough: day("Closing Date:")}
	return true
}
