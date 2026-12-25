package sources

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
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

// A TokyoDev posting that redirects off TokyoDev is refused, not followed, and a board whose
// every new posting was refused fails instead of passing as a run with nothing new.
func TestSitemapLDJSONFailsWhenTheTierRefusesEveryPostingRedirect(t *testing.T) {
	scraplingEnv(t)
	registry := map[string]Source{"sitemapldjson": NewSitemapLDJSON(NewClient())}
	if err := ApplyScraplingEgress(registry); err != nil {
		t.Fatal(err)
	}
	s := registry["sitemapldjson"].(sitemapldjson)
	const posting = "https://www.tokyodev.com/companies/acme/jobs/backend"
	var escaped []string
	s.http.(sitemapldjsonHostSplit).tier.(*Client).httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		answer := func(code int, body string) *http.Response {
			return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
		}
		switch r.URL.String() {
		case "https://www.tokyodev.com/sitemap.xml":
			return answer(http.StatusOK, sitemapLDJSONURLSet(posting)), nil
		case posting:
			resp := answer(http.StatusFound, "")
			resp.Header.Set("Location", "https://elsewhere.example/jobs/backend")
			return resp, nil
		}
		escaped = append(escaped, r.URL.String())
		return answer(http.StatusOK, sitemapLDJSONPage("Role", "Co", "desc", `"FULL_TIME"`)), nil
	})
	_, err := s.FetchNew(context.Background(), CompanyEntry{
		Company: "TokyoDev",
		Board:   "https://www.tokyodev.com/sitemap.xml",
		Region:  "https://www.tokyodev.com/companies/*/jobs/*",
	}, func(string) bool { return false })
	if err == nil {
		t.Error("a board whose only new posting redirected off TokyoDev passed as a quiet run")
	}
	if len(escaped) > 0 {
		t.Errorf("the redirect was followed to %v", escaped)
	}
}
