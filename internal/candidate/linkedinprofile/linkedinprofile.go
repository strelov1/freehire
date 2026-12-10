// Package linkedinprofile reads a person's public LinkedIn profile into plain CV text, so the
// onboarding can read a profile through the same parse as an uploaded CV.
//
// The page is the one LinkedIn serves a signed-out visitor: a schema.org Person in JSON-LD
// (name, location, the about text) and the profile sections (experience, education,
// languages, …) as HTML. Only those parts become text; the feed, recommendations, sign-in
// dialogs and the right rail are left out.
package linkedinprofile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

var (
	// ErrBadURL is input that is not a linkedin.com/in/<handle> profile address.
	ErrBadURL = errors.New("linkedinprofile: not a LinkedIn profile URL")
	// ErrUnavailable is a profile LinkedIn did not serve: not found, private, or answered with
	// its sign-in wall instead of the public page.
	ErrUnavailable = errors.New("linkedinprofile: profile is not publicly available")
)

// errTooLarge is a page over maxPageBytes; it is not read rather than read cut off.
var errTooLarge = fmt.Errorf("linkedinprofile: page is over %d bytes", maxPageBytes)

// maxPageBytes bounds how much of the page is read. A public profile measured ~0.7 MB.
const maxPageBytes = 8 << 20

// handleRe is LinkedIn's public profile handle: letters, digits, hyphens and underscores,
// plus the percent-escapes of a non-ASCII vanity name.
var handleRe = regexp.MustCompile(`^[\p{L}\p{N}_%-]{2,100}$`)

// ProfileURL validates raw as a LinkedIn profile address and returns its canonical form,
// https://www.linkedin.com/in/<handle>/. It accepts the address with or without a scheme,
// any country subdomain (de.linkedin.com), and trailing paths or queries (/details/…, ?trk=).
func ProfileURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrBadURL
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return "", ErrBadURL
	}
	host := strings.ToLower(u.Hostname())
	if host != "linkedin.com" && !strings.HasSuffix(host, ".linkedin.com") {
		return "", ErrBadURL
	}
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	if len(parts) < 2 || parts[0] != "in" || !handleRe.MatchString(parts[1]) {
		return "", ErrBadURL
	}
	return "https://www.linkedin.com/in/" + parts[1] + "/", nil
}

// Fetcher reads a public profile page. Its client must reach LinkedIn as a signed-out browser
// does; a plain Go client is answered with the sign-in wall.
type Fetcher struct {
	client *http.Client
}

// NewFetcher builds a Fetcher over client.
func NewFetcher(client *http.Client) *Fetcher { return &Fetcher{client: client} }

// maxRedirects bounds how many profile-to-profile redirects a fetch follows: a renamed
// handle answers with one to its new address.
const maxRedirects = 2

// Fetch reads the profile at profileURL (as ProfileURL returns it) into CV text. A redirect
// to another public profile (a renamed handle) is followed; any other redirect, a 999
// (LinkedIn's refusal) and a final page on the sign-in wall mean the page was not served.
func (f *Fetcher) Fetch(ctx context.Context, profileURL string) (string, error) {
	for range maxRedirects + 1 {
		page, next, err := f.get(ctx, profileURL)
		if err != nil {
			return "", err
		}
		if next == "" {
			return withProfileLink(page, profileURL), nil
		}
		profileURL = next
	}
	return "", ErrUnavailable
}

// withProfileLink puts the profile's address on the line under the name, where a CV keeps its
// contact links, so the read files it as the account's LinkedIn link.
func withProfileLink(text, profileURL string) string {
	name, rest, _ := strings.Cut(text, "\n")
	return name + "\n" + profileURL + "\n" + rest
}

// get reads one page: its CV text, or the profile address it redirects to.
func (f *Fetcher) get(ctx context.Context, profileURL string) (text, next string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profileURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := f.client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("linkedinprofile: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if next, ok := profileRedirect(req.URL, resp.Header.Get("Location")); ok && next != profileURL {
			return "", next, nil
		}
		return "", "", ErrUnavailable
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == 999 || signInWall(resp.Request) {
		return "", "", ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("linkedinprofile: fetch: upstream answered %d", resp.StatusCode)
	}
	// One byte past the limit tells a page that was cut off from one that fits: a cut page
	// would read as a profile with its later sections missing.
	page, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("linkedinprofile: read: %w", err)
	}
	if len(page) > maxPageBytes {
		return "", "", errTooLarge
	}
	text, err = Text(page)
	return text, "", err
}

// profileRedirect is the canonical profile address a redirect's Location names, resolved
// against the requested address; ok is false for anywhere that is not a public profile.
func profileRedirect(from *url.URL, location string) (string, bool) {
	if location == "" {
		return "", false
	}
	to, err := from.Parse(location)
	if err != nil {
		return "", false
	}
	next, err := ProfileURL(to.String())
	return next, err == nil
}

// signInWall reports whether the fetch ended on LinkedIn's sign-in wall rather than the
// profile: the wall is a redirect to /authwall or /login.
func signInWall(final *http.Request) bool {
	if final == nil || final.URL == nil {
		return false
	}
	p := final.URL.Path
	return strings.HasPrefix(p, "/authwall") || strings.HasPrefix(p, "/login") || strings.HasPrefix(p, "/uas/login")
}

// person is the part of the page's schema.org Person this package reads.
type person struct {
	Type        any    `json:"@type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Address     struct {
		Locality string `json:"addressLocality"`
	} `json:"address"`
}

// sections are the profile sections that become CV text, by their data-section name, with
// the heading each is given.
var sections = map[string]string{
	"summary":           "About",
	"experience":        "Experience",
	"educationsDetails": "Education",
	"education":         "Education",
	"languages":         "Languages",
	"certifications":    "Licenses & certifications",
	"projects":          "Projects",
	"volunteering":      "Volunteering",
	"honors-and-awards": "Honors & awards",
	"publications":      "Publications",
	"courses":           "Courses",
	"skills":            "Skills",
	"patents":           "Patents",
	"test-scores":       "Test scores",
	"organizations":     "Organizations",
}

// Text turns a public profile page into CV text: the name, headline and location, then each
// profile section under its heading. It reports ErrUnavailable for a page with no Person,
// which is what the sign-in wall and the not-found page are.
func Text(page []byte) (string, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return "", fmt.Errorf("linkedinprofile: parse: %w", err)
	}
	p, ok := findPerson(doc)
	if !ok {
		return "", ErrUnavailable
	}

	var b strings.Builder
	writeLine(&b, p.Name)
	if h := findByClass(doc, "top-card-layout__headline"); h != nil {
		writeLine(&b, inlineText(h))
	}
	writeLine(&b, p.Address.Locality)

	wroteAbout := false
	seen := map[string]bool{}
	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "section" {
			return true
		}
		name := attr(n, "data-section")
		heading, known := sections[name]
		if !known || seen[heading] {
			// Any other named section (posts, articles, the rail) is not descended into: a CV
			// section does not nest inside one.
			return name == ""
		}
		seen[heading] = true
		body := blockText(n, heading)
		if body == "" {
			return false
		}
		if heading == "About" {
			wroteAbout = true
		}
		b.WriteString("\n" + heading + "\n" + body + "\n")
		return false
	})
	if !wroteAbout && strings.TrimSpace(p.Description) != "" {
		b.WriteString("\nAbout\n" + strings.TrimSpace(p.Description) + "\n")
	}
	return strings.TrimSpace(b.String()), nil
}

// findPerson reads the first schema.org Person out of the page's JSON-LD, alone or in a graph.
func findPerson(doc *html.Node) (person, bool) {
	var found person
	ok := false
	walk(doc, func(n *html.Node) bool {
		if ok {
			return false
		}
		if n.Type != html.ElementNode || n.Data != "script" || attr(n, "type") != "application/ld+json" || n.FirstChild == nil {
			return true
		}
		raw := []byte(n.FirstChild.Data)
		var graph struct {
			Graph []json.RawMessage `json:"@graph"`
		}
		nodes := []json.RawMessage{raw}
		if json.Unmarshal(raw, &graph) == nil && len(graph.Graph) > 0 {
			nodes = graph.Graph
		}
		for _, node := range nodes {
			var p person
			if json.Unmarshal(node, &p) == nil && isPerson(p.Type) && strings.TrimSpace(p.Name) != "" {
				found, ok = p, true
				return false
			}
		}
		return false
	})
	return found, ok
}

func isPerson(t any) bool {
	switch v := t.(type) {
	case string:
		return v == "Person"
	case []any:
		for _, e := range v {
			if s, _ := e.(string); s == "Person" {
				return true
			}
		}
	}
	return false
}

// blockElements end a line of text.
var blockElements = map[string]bool{
	"p": true, "div": true, "li": true, "ul": true, "ol": true, "br": true, "section": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "tr": true,
}

// skipElements hold no CV text: code, controls and the sign-in prompts LinkedIn interleaves.
var skipElements = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true, "button": true,
	"svg": true, "img": true, "form": true, "dialog": true, "code": true,
}

// boilerplate is chrome LinkedIn repeats inside sections; a line equal to one is dropped.
var boilerplate = map[string]bool{
	"show more": true, "show less": true, "see more": true, "see less": true,
	"see all": true, "…see more": true, "…more": true,
}

// blockText renders a section as lines: one per block element, whitespace collapsed, the
// section's own heading and LinkedIn's show-more chrome dropped.
func blockText(n *html.Node, heading string) string {
	var raw strings.Builder
	var render func(*html.Node)
	render = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			raw.WriteString(n.Data)
			return
		case html.ElementNode:
			if skipElements[n.Data] || attr(n, "role") == "dialog" || attr(n, "aria-hidden") == "true" {
				return
			}
			if blockElements[n.Data] {
				raw.WriteString("\n")
				defer raw.WriteString("\n")
			}
		case html.ErrorNode, html.DocumentNode, html.CommentNode, html.DoctypeNode, html.RawNode:
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			render(c)
		}
	}
	render(n)

	var lines []string
	for line := range strings.SplitSeq(raw.String(), "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if !hasWord(line) || boilerplate[strings.ToLower(line)] {
			continue
		}
		if len(lines) == 0 && strings.EqualFold(line, heading) {
			continue
		}
		if len(lines) > 0 && lines[len(lines)-1] == line {
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// hasWord reports whether line holds a letter or a digit; a lone dash or dot is layout.
func hasWord(line string) bool {
	return strings.IndexFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

// inlineText is n's text on one line.
func inlineText(n *html.Node) string {
	return strings.Join(strings.Fields(blockText(n, "")), " ")
}

func writeLine(b *strings.Builder, s string) {
	if s = strings.TrimSpace(s); s != "" {
		b.WriteString(s + "\n")
	}
}

// walk visits n and its descendants in document order; visit returns whether to descend.
func walk(n *html.Node, visit func(*html.Node) bool) {
	if !visit(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, visit)
	}
}

func findByClass(doc *html.Node, class string) *html.Node {
	var found *html.Node
	walk(doc, func(n *html.Node) bool {
		if found != nil {
			return false
		}
		if n.Type == html.ElementNode && hasClass(n, class) {
			found = n
			return false
		}
		return true
	})
	return found
}

func hasClass(n *html.Node, class string) bool {
	return strings.Contains(" "+strings.Join(strings.Fields(attr(n, "class")), " ")+" ", " "+class+" ")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
