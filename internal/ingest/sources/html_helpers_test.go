package sources

import (
	"strings"

	"golang.org/x/net/html"
)

// jobPostingHTML is a position page carrying the schema.org JobPosting ld+json block
// Breezy server-renders; the adapter reads only the description from it.
func jobPostingHTML(title, desc string) string {
	return `<html><head><script type="application/ld+json">` +
		`{"@context":"https://schema.org/","@type":"JobPosting","title":"` + title +
		`","description":"` + desc + `","datePosted":"2025-01-14"}` +
		`</script></head><body>page</body></html>`
}

// ldPage wraps a raw ld+json body in a minimal HTML page.
func ldPage(body string) *html.Node {
	n, _ := html.Parse(strings.NewReader(
		`<html><body><script type="application/ld+json">` + body + `</script></body></html>`))
	return n
}
