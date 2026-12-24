package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// isolvedSitemapJobID captures the numeric posting id from a /jobs/<id> URL in an iSolved
// Hire / ApplicantPro sitemap.
var isolvedSitemapJobID = regexp.MustCompile(`/jobs/(\d+)`)

// isolvedProber probes an iSolved Hire / ApplicantPro tenant (slug = subdomain) by counting
// the distinct /jobs/<id> URLs in its sitemap.xml; a non-zero count is a live board. Host
// distinguishes the two sibling platforms. The employer name comes from the seed.
//
// A sitemap past the client's body cap (ApplicantPro publishes a marketing page per city in it)
// is counted from the head GetText returns, so the count of an oversized one is a floor (give or
// take an id the cut splits).
type isolvedProber struct{ host string }

func (p isolvedProber) probe(ctx context.Context, c httpClient, slug string) (string, int, error) {
	body, err := c.GetText(ctx, fmt.Sprintf("https://%s.%s/sitemap.xml", slug, p.host))
	var tooLarge *sources.BodyTooLargeError
	if err != nil && !errors.As(err, &tooLarge) {
		return "", 0, nil
	}
	ids := map[string]struct{}{}
	for _, m := range isolvedSitemapJobID.FindAllStringSubmatch(body, -1) {
		ids[m[1]] = struct{}{}
	}
	return "", len(ids), nil
}
