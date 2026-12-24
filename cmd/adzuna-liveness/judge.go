package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// maxBodyBytes bounds one page read; it only has to stop a runaway answer.
const maxBodyBytes = 4 << 20

// adzunaHost matches Adzuna's country sites (www.adzuna.com, .de, .co.uk, .com.au).
var adzunaHost = regexp.MustCompile(`^www\.adzuna\.(com|[a-z]{2}|com?\.[a-z]{2})$`)

// adzunaPageURL turns a row's stored url into the posting's own page, on the country site that
// lists it: each site carries its own inventory, and www.adzuna.com answers 404 for a posting
// that is live on adzuna.de. The stored url is either that page (/details/<id>) or the
// ad-network redirect (/land/ad/<id>), which answers "Access Denied" to non-browsers. The query
// is kept because it is what the API issued the link with: a plain request carrying it is
// answered, and one without it meets a challenge.
func adzunaPageURL(externalID, rawURL string) (string, bool) {
	id, ok := postingID(externalID)
	if !ok {
		return "", false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || !adzunaHost.MatchString(u.Host) {
		return "", false
	}
	site, found := strings.CutSuffix(u.Path, "/details/"+id)
	if !found {
		site, found = strings.CutSuffix(u.Path, "/land/ad/"+id)
	}
	if !found || (site != "" && site != "/jobs") {
		return "", false
	}
	u.Path = site + "/details/" + id
	return u.String(), true
}

// wellfoundJobsPrefix is where every Wellfound posting page lives: /jobs/<id>-<title slug>.
const wellfoundJobsPrefix = "https://wellfound.com/jobs/"

// wellfoundPageURL returns the stored posting page when it is provably this row's page. The
// URL cannot be rebuilt from the id: Wellfound answers 404 for a LIVE posting asked for
// without its title slug, which would close every posting probed. So the stored url is
// accepted only when it names exactly the row's posting id; any other page's 404 would close a
// posting nobody asked about.
func wellfoundPageURL(externalID, url string) (string, bool) {
	id, ok := postingID(externalID)
	if !ok {
		return "", false
	}
	slug, found := strings.CutPrefix(url, wellfoundJobsPrefix+id+"-")
	if !found || slug == "" || strings.ContainsAny(slug, "/?#") {
		return "", false
	}
	return url, true
}

// postingID reads the posting id from a board-namespaced external_id ("it-jobs:5922558051"):
// the part after the last colon, which must be all digits. Anything else is a row this worker
// does not understand, and a URL built from it would read some other page.
func postingID(externalID string) (string, bool) {
	id := externalID[strings.LastIndex(externalID, ":")+1:]
	if id == "" {
		return "", false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return id, true
}

// canonicalLink finds the page's <link rel="canonical">, whatever order its attributes come in.
var canonicalLink = regexp.MustCompile(`<link[^>]*rel="canonical"[^>]*>`)

// classify reads one answer from a source's own posting page, in three shapes:
//
//   - 404 or 410: the source says the posting is gone.
//   - 200 on a page that is the posting's: it carries the schema.org JobPosting block, or, for the
//     live postings published without one, names pageURL as its canonical address.
//   - anything else is not an answer: a refusal, a rate limit, a redirect elsewhere, or a 200
//     that is a challenge or interstitial.
func classify(pageURL string, status int, body string) (liveness.Verdict, bool) {
	switch {
	case status == http.StatusNotFound || status == http.StatusGone:
		return liveness.Expired, true
	case status == http.StatusOK && (strings.Contains(body, "JobPosting") || namesItself(pageURL, body)):
		return liveness.Live, true
	default:
		return liveness.Uncertain, false
	}
}

func namesItself(pageURL, body string) bool {
	page, _, _ := strings.Cut(pageURL, "?")
	return strings.Contains(canonicalLink.FindString(body), `href="`+page+`"`)
}

// getter reads one page: its status and body.
type getter func(ctx context.Context, pageURL string) (status int, body string, err error)

// direct asks the source itself, under the project's own User-Agent. Redirects are not followed:
// a 404 is evidence only from the posting's own page.
func direct(client *http.Client) getter {
	own := *client
	own.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return func(ctx context.Context, pageURL string) (int, string, error) {
		status, _, body, err := liveness.Fetch(ctx, &own, pageURL)
		return status, body, err
	}
}

// proxied asks through the Scrapling rotating proxy, so each attempt is a fresh exit IP past a
// challenge. The service sends its own browser headers.
func proxied(client *http.Client) getter {
	return func(ctx context.Context, pageURL string) (int, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			return 0, "", err
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		if err != nil {
			return 0, "", err
		}
		return resp.StatusCode, string(body), nil
	}
}

// probe asks the source about one posting up to attempts times, stopping at the first answer. A
// transport failure counts as an attempt with no answer and is never read as a verdict.
func probe(ctx context.Context, get getter, pageURL string, attempts int) (liveness.Verdict, int, error) {
	var lastErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return liveness.Uncertain, i, ctx.Err()
		}
		status, body, err := get(ctx, pageURL)
		if err != nil {
			lastErr = err
			continue
		}
		if verdict, answered := classify(pageURL, status, body); answered {
			return verdict, i + 1, nil
		}
	}
	return liveness.Uncertain, attempts, lastErr
}
