package sources

import (
	"context"
	"encoding/xml"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// readFixture returns a file, given by its path from this directory.
func readFixture(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // a fixture the test names
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func parseFixture(t *testing.T, path string) *html.Node {
	t.Helper()
	return parseHTML(t, readFixture(t, path))
}

func parseHTML(t *testing.T, s string) *html.Node {
	t.Helper()
	n, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	return n
}

// urlsetXML renders a sitemap listing the given page URLs.
func urlsetXML(locs ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><urlset>` + locElements("url", locs) + `</urlset>`
}

// sitemapIndexXML renders a sitemap index pointing at the given sub-sitemaps.
func sitemapIndexXML(locs ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><sitemapindex>` + locElements("sitemap", locs) + `</sitemapindex>`
}

func locElements(tag string, locs []string) string {
	var b strings.Builder
	for _, l := range locs {
		b.WriteString("<" + tag + "><loc>" + l + "</loc></" + tag + ">")
	}
	return b.String()
}

func jobsByID(jobs []Job) map[string]Job {
	out := map[string]Job{}
	for _, j := range jobs {
		out[j.ExternalID] = j
	}
	return out
}

// unreadableMarkers returns the postings an adapter marked Unreadable — what it yields in
// place of a detail it could not read, so the crawl reports a hole in its evidence rather
// than an absence (see Job.Unreadable).
func unreadableMarkers(jobs []Job) []Job {
	var out []Job
	for _, j := range jobs {
		if j.Unreadable {
			out = append(out, j)
		}
	}
	return out
}

// readPostings is unreadableMarkers' complement: the postings the crawl actually read.
func readPostings(jobs []Job) []Job {
	var out []Job
	for _, j := range jobs {
		if !j.Unreadable {
			out = append(out, j)
		}
	}
	return out
}

// fakeHTTP is a test HTTPClient: it records the requested URL and decodes a canned
// body, so adapter tests exercise field mapping without the network. Shared by every
// adapter test in this package.
type fakeHTTP struct {
	body       string
	err        error
	gotURL     string
	gotHeaders map[string]string
}

func (f *fakeHTTP) GetJSON(_ context.Context, url string, v any) error {
	f.gotURL = url
	if f.err != nil {
		return f.err
	}
	return json.Unmarshal([]byte(f.body), v)
}

// GetJSONResolved reports the requested URL as the final one: fakeHTTP models a plain
// response, and a test that needs a redirect uses routedHTTP.routeRedirect instead.
func (f *fakeHTTP) GetJSONResolved(_ context.Context, url string, v any) (string, error) {
	f.gotURL = url
	if f.err != nil {
		return url, f.err
	}
	return url, json.Unmarshal([]byte(f.body), v)
}

func (f *fakeHTTP) GetJSONWithHeaders(_ context.Context, url string, headers map[string]string, v any) error {
	f.gotURL = url
	f.gotHeaders = headers
	if f.err != nil {
		return f.err
	}
	return json.Unmarshal([]byte(f.body), v)
}

func (f *fakeHTTP) PostJSONWithHeaders(_ context.Context, url string, headers map[string]string, _, v any) error {
	f.gotURL = url
	f.gotHeaders = headers
	if f.err != nil {
		return f.err
	}
	return json.Unmarshal([]byte(f.body), v)
}

func (f *fakeHTTP) GetXML(_ context.Context, url string, v any) error {
	f.gotURL = url
	if f.err != nil {
		return f.err
	}
	return xml.Unmarshal([]byte(f.body), v)
}

func (f *fakeHTTP) PostJSON(_ context.Context, url string, _, v any) error {
	f.gotURL = url
	if f.err != nil {
		return f.err
	}
	return json.Unmarshal([]byte(f.body), v)
}

func (f *fakeHTTP) PostFormJSON(ctx context.Context, u string, _ url.Values, v any) error {
	return f.PostJSON(ctx, u, nil, v)
}

func (f *fakeHTTP) GetHTML(_ context.Context, url string) (*html.Node, error) {
	f.gotURL = url
	if f.err != nil {
		return nil, f.err
	}
	return html.Parse(strings.NewReader(f.body))
}

// GetHTMLResolved is GetHTML for a page served at the address that was asked for.
func (f *fakeHTTP) GetHTMLResolved(ctx context.Context, url string) (*html.Node, string, error) {
	root, err := f.GetHTML(ctx, url)
	return root, url, err
}

func (f *fakeHTTP) GetTextWithHeaders(_ context.Context, url string, headers map[string]string) (string, error) {
	f.gotURL = url
	f.gotHeaders = headers
	if f.err != nil {
		return "", f.err
	}
	return f.body, nil
}

func intPtr(v int) *int { return &v }

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// servePage records a request for u in gets and answers pages[u] parsed, or code when the fake holds
// no such page.
func servePage(mu *sync.Mutex, gets *[]string, pages map[string]string, u string, code int) (*html.Node, error) {
	mu.Lock()
	*gets = append(*gets, u)
	mu.Unlock()
	body, ok := pages[u]
	if !ok {
		return nil, &StatusError{Method: "GET", Code: code, URL: u}
	}
	return html.Parse(strings.NewReader(body))
}
