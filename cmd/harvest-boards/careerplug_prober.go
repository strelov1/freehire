package main

import (
	"context"
	"fmt"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// careerplugProber validates a CareerPlug board "<slug>" by counting the postings linked
// from its /jobs listing page ("<slug>.careerplug.com/jobs"). CareerPlug's listing exposes
// no single account name (the adapter reads a per-posting employer from each job's JSON-LD),
// so the prober returns an empty name.
type careerplugProber struct{}

// careerplugJobLink captures a posting's numeric id from a job link (/jobs/<id>), so duplicate
// links to one posting count once and pagination links are ignored.
var careerplugJobLink = regexp.MustCompile(`/jobs/(\d+)`)

func (careerplugProber) probe(ctx context.Context, c httpClient, slug string) (string, int, error) {
	root, err := c.GetHTML(ctx, fmt.Sprintf("https://%s.careerplug.com/jobs", slug))
	if err != nil {
		return "", 0, nil
	}
	ids := map[string]bool{}
	walk(root, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, a := range n.Attr {
				if a.Key == "href" {
					if m := careerplugJobLink.FindStringSubmatch(a.Val); m != nil {
						ids[m[1]] = true
					}
				}
			}
		}
	})
	if len(ids) == 0 {
		return "", 0, nil
	}
	return "", len(ids), nil
}
