package main

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// pageupPages answers the search page with a status, and the feed with its canned body or a 404.
type pageupPages struct {
	fakeGetter
	search sources.StatusError
}

func (p pageupPages) GetJSONWithHeaders(context.Context, string, map[string]string, any) error {
	return &p.search
}

func (p pageupPages) GetXML(ctx context.Context, url string, v any) error {
	err := p.fakeGetter.GetXML(ctx, url, v)
	if errors.Is(err, errMissing) {
		return &sources.StatusError{Code: http.StatusNotFound, URL: url}
	}
	return err
}

func TestPageupProbe(t *testing.T) {
	const feed = "https://careers.pageuppeople.com/1000/cw/en/rss"
	item := `<item><title>Planner</title><link>https://careers.pageuppeople.com/1000/cw/en/job/496713</link></item>`
	for _, tc := range []struct {
		name        string
		pages       pageupPages
		wantN       int
		wantErr     bool
		wantRefused int
	}{
		{name: "a career site on the employer's own domain", wantN: 1, pages: pageupPages{
			fakeGetter: fakeGetter{feed: `<rss><channel>` + item + `</channel></rss>`},
			search:     sources.StatusError{Code: http.StatusFound, Location: "https://careers.knox.vic.gov.au"},
		}},
		{name: "no such tenant", pages: pageupPages{search: sources.StatusError{Code: http.StatusNotFound}}},
		{name: "a refusal the run's guard has to see", wantErr: true, wantRefused: 1, pages: pageupPages{
			search: sources.StatusError{Code: http.StatusTooManyRequests},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCountingClient(tc.pages)
			name, n, err := pageupProber{}.probe(context.Background(), c, "1000")
			if name != "" || n != tc.wantN || (err != nil) != tc.wantErr || c.refused() != tc.wantRefused {
				t.Errorf("probe = (%q, %d, %v) with %d refused, want %d postings, error %t, %d refused",
					name, n, err, c.refused(), tc.wantN, tc.wantErr, tc.wantRefused)
			}
		})
	}
}
