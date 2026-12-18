package sources

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"golang.org/x/net/html"
)

// recordingSitemapHTTP records which URLs reached it.
type recordingSitemapHTTP struct{ got *[]string }

func (r recordingSitemapHTTP) GetHTML(_ context.Context, raw string) (*html.Node, error) {
	*r.got = append(*r.got, raw)
	return &html.Node{}, nil
}

func (r recordingSitemapHTTP) GetLargeText(_ context.Context, raw string) (string, error) {
	*r.got = append(*r.got, raw)
	return "", nil
}

func TestSitemapLDJSONHostSplitRoutesEachRequestByHost(t *testing.T) {
	var plain, tier []string
	split := sitemapldjsonHostSplit{plain: recordingSitemapHTTP{&plain}, tier: recordingSitemapHTTP{&tier}}
	ctx := context.Background()
	const (
		tdSitemap = "https://www.tokyodev.com/sitemap.xml"
		tdPage    = "https://www.tokyodev.com/companies/acme/jobs/backend-engineer"
		other     = "https://vseti.app/sitemap.xml"
	)
	if _, err := split.GetLargeText(ctx, tdSitemap); err != nil {
		t.Fatal(err)
	}
	if _, err := split.GetHTML(ctx, tdPage); err != nil {
		t.Fatal(err)
	}
	if _, err := split.GetLargeText(ctx, other); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tier, []string{tdSitemap, tdPage}) || !slices.Equal(plain, []string{other}) {
		t.Errorf("tier got %v, plain got %v", tier, plain)
	}
}

func TestSitemapLDJSONTierRedirectStopsAfterTenHops(t *testing.T) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://www.tokyodev.com/companies/acme/jobs/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sitemapldjsonTierRedirect(req, make([]*http.Request, 9)); err != nil {
		t.Errorf("ninth hop refused: %v", err)
	}
	if err := sitemapldjsonTierRedirect(req, make([]*http.Request, 10)); err == nil {
		t.Error("a tenth hop was allowed")
	}
}
