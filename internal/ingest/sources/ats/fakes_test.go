package ats

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/platform/json"
)

// fakeHTTP is a test JSONGetter: it records the requested URL and decodes a canned body,
// or fails with err. sources' own fakeHTTP serves the adapters still in that package.
type fakeHTTP struct {
	body   string
	err    error
	gotURL string
}

func (f *fakeHTTP) GetJSON(_ context.Context, url string, v any) error {
	f.gotURL = url
	if f.err != nil {
		return f.err
	}
	return json.Unmarshal([]byte(f.body), v)
}

// routedHTTP is a test JSONPoster that answers each request with the body of the first route
// whose match is a substring of the URL, and fails a URL no route matches.
type routedHTTP struct {
	mu     sync.Mutex
	routes []struct{ match, body string }
}

func (r *routedHTTP) route(match, body string) *routedHTTP {
	r.routes = append(r.routes, struct{ match, body string }{match, body})
	return r
}

func (r *routedHTTP) PostJSON(_ context.Context, url string, _, v any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rt := range r.routes {
		if strings.Contains(url, rt.match) {
			return json.Unmarshal([]byte(rt.body), v)
		}
	}
	return fmt.Errorf("routedHTTP: no route for %s", url)
}

// pageHTTP is a test client for adapters that read a JSON listing and HTML detail pages: it
// answers each request with the body of the first route whose match is a substring of the URL,
// and fails a URL no route matches.
type pageHTTP struct {
	routes []struct{ match, body string }
}

func (r *pageHTTP) route(match, body string) *pageHTTP {
	r.routes = append(r.routes, struct{ match, body string }{match, body})
	return r
}

func (r *pageHTTP) body(url string) (string, error) {
	for _, rt := range r.routes {
		if strings.Contains(url, rt.match) {
			return rt.body, nil
		}
	}
	return "", fmt.Errorf("pageHTTP: no route for %s", url)
}

func (r *pageHTTP) GetJSON(_ context.Context, url string, v any) error {
	body, err := r.body(url)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(body), v)
}

func (r *pageHTTP) GetHTML(_ context.Context, url string) (*html.Node, error) {
	body, err := r.body(url)
	if err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(body))
}

// unreadableMarkers returns the postings an adapter marked Unreadable — what it yields in
// place of a detail it could not read — and readPostings their complement: the postings the
// crawl actually read.
func unreadableMarkers(jobs []kit.Job) []kit.Job {
	var out []kit.Job
	for _, j := range jobs {
		if j.Unreadable {
			out = append(out, j)
		}
	}
	return out
}

func readPostings(jobs []kit.Job) []kit.Job {
	var out []kit.Job
	for _, j := range jobs {
		if !j.Unreadable {
			out = append(out, j)
		}
	}
	return out
}
