package ats

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/platform/json"
)

// fakeHTTP is a test client: it records the requested URL and decodes a canned body,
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

func (f *fakeHTTP) GetXML(_ context.Context, url string, v any) error {
	f.gotURL = url
	if f.err != nil {
		return f.err
	}
	return xml.Unmarshal([]byte(f.body), v)
}

func (f *fakeHTTP) GetHTML(_ context.Context, url string) (*html.Node, error) {
	f.gotURL = url
	if f.err != nil {
		return nil, f.err
	}
	return html.Parse(strings.NewReader(f.body))
}

// routedHTTP matches the first route whose pattern appears in the request URL.
type routedHTTP struct {
	routes []testRoute
}

type testRoute struct {
	match string
	body  string
	final string
	err   error
}

func (r *routedHTTP) route(match, body string) *routedHTTP {
	r.routes = append(r.routes, testRoute{match: match, body: body})
	return r
}

func (r *routedHTTP) routeErr(match string, err error) *routedHTTP {
	r.routes = append(r.routes, testRoute{match: match, err: err})
	return r
}

func (r *routedHTTP) routeRedirect(match, final string) *routedHTTP {
	r.routes = append(r.routes, testRoute{match: match, final: final, err: errors.New("redirected to HTML")})
	return r
}

func (r *routedHTTP) GetJSON(ctx context.Context, url string, v any) error {
	_, err := r.GetJSONResolved(ctx, url, v)
	return err
}

func (r *routedHTTP) GetJSONResolved(_ context.Context, url string, v any) (string, error) {
	rt := r.matchRoute(url)
	if rt.err != nil {
		return rt.final, rt.err
	}
	return rt.final, json.Unmarshal([]byte(rt.body), v)
}

func (r *routedHTTP) GetXML(_ context.Context, url string, v any) error {
	rt := r.matchRoute(url)
	if rt.err != nil {
		return rt.err
	}
	return xml.Unmarshal([]byte(rt.body), v)
}

func (r *routedHTTP) GetHTML(_ context.Context, url string) (*html.Node, error) {
	rt := r.matchRoute(url)
	if rt.err != nil {
		return nil, rt.err
	}
	return html.Parse(strings.NewReader(rt.body))
}

func (r *routedHTTP) matchRoute(url string) testRoute {
	for _, rt := range r.routes {
		if strings.Contains(url, rt.match) {
			if rt.final == "" {
				rt.final = url
			}
			return rt
		}
	}
	return testRoute{final: url, err: fmt.Errorf("routedHTTP: no route for %s", url)}
}

func (r *routedHTTP) PostJSON(ctx context.Context, url string, _, v any) error {
	return r.GetJSON(ctx, url, v)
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
