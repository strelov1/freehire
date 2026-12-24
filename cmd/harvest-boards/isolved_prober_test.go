package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// truncatedGetter answers GetText the way the real client does for a body past its cap: the
// bytes it did read, together with a BodyTooLargeError.
type truncatedGetter struct{ fakeGetter }

func (g truncatedGetter) GetText(ctx context.Context, url string) (string, error) {
	body, err := g.fakeGetter.GetText(ctx, url)
	if err != nil {
		return "", err
	}
	return body, &sources.BodyTooLargeError{URL: url, Limit: 8 << 20}
}

func TestIsolvedProbe(t *testing.T) {
	for _, host := range []string{"isolvedhire.com", "applicantpro.com"} {
		sitemap := func(slug string) string { return "https://" + slug + "." + host + "/sitemap.xml" }
		// Both posting URL spellings, and one posting listed under both: two distinct ids.
		live := `<urlset><url><loc>https://acme.` + host + `/jobs/101</loc></url>` +
			`<url><loc>https://acme.` + host + `/jobs/101.html</loc></url>` +
			`<url><loc>https://acme.` + host + `/jobs/202.html</loc></url></urlset>`
		pages := fakeGetter{
			sitemap("acme"):  live,
			sitemap("quiet"): `<urlset><url><loc>https://quiet.` + host + `/jobs</loc></url></urlset>`,
		}
		for _, tc := range []struct {
			name   string
			getter httpClient
			slug   string
			wantN  int
		}{
			{"live tenant", pages, "acme", 2},
			{"no posting URL", pages, "quiet", 0},
			{"failed request", pages, "gone", 0},
			{"sitemap past the body cap", truncatedGetter{pages}, "acme", 2},
		} {
			t.Run(host+"/"+tc.name, func(t *testing.T) {
				name, n, err := (isolvedProber{host: host}).probe(context.Background(), tc.getter, tc.slug)
				if name != "" || n != tc.wantN || err != nil {
					t.Errorf(`probe = (%q, %d, %v), want ("", %d, nil)`, name, n, err, tc.wantN)
				}
			})
		}
	}
}
