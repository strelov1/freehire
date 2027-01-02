package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/scraplingfetch"
	"github.com/strelov1/freehire/internal/platform/worker"
)

const (
	linkedInGuestPosting = "https://www.linkedin.com/jobs-guest/jobs/api/jobPosting/"
	// linkedInProxyTimeout is the proxied client's own timeout (linkedInClient).
	linkedInProxyTimeout = 60 * time.Second
)

// linkedInClient routes the LinkedIn pass through the Scrapling tier's rotating proxy, the way
// the crawl reaches LinkedIn (sources.scraplingProviders): a direct request from the crawl host
// is refused (two of four runs before 2026-11-22 stopped on their first probe), and the pass
// then could not keep up with the ~5k crawled postings a day that drop out of the search slice,
// most of them closed. Without SCRAPLING_FETCH_URL it keeps the direct client and its old budget.
func linkedInClient(direct *http.Client) (*http.Client, bool) {
	raw := strings.TrimSpace(os.Getenv("SCRAPLING_FETCH_URL"))
	if raw == "" {
		return direct, false
	}
	tr, err := scraplingfetch.New(scraplingfetch.Config{URL: raw, Token: strings.TrimSpace(os.Getenv("SCRAPLING_FETCH_TOKEN"))},
		scraplingfetch.ModeHTTP, true, linkedInProxyTimeout)
	if err != nil {
		log.Printf("liveness: linkedin stays direct: %v", err)
		return direct, false
	}
	return &http.Client{Transport: tr}, true
}

// LinkedIn's guest search is only a recent slice, so absence is never a removal. The job's own
// explicit closed notice is evidence even though it returns HTTP 200, and so is a 404/410 for the
// guest posting URL itself (an unknown id answers 404; every listed posting sampled answered 200).
// Through the proxy each request leaves from a new exit IP, so a refusal names one throttled
// exit and is retried; a refusal on every attempt pauses the pass, and only three in a row
// stop it. LinkedIn refuses two exits in three at any load we put on them (2026-12-31 to
// 2027-01-02), and the fetch tier tries three exits an attempt: three attempts ended refused once
// in 37 probes and spent up to five hours of a run on pauses; six do once in 1,350. An answer
// takes about four seconds, so two workers stay under the pace of one probe a second.
// Never-probed postings are read from both ends of the pool: the most recently unseen
// are the ones visitors still open, and the longest unseen are the likeliest closed (23 of 26
// sampled past 30 days, against 12 of 26 in the first week, 2026-12-24).
func linkedInPass(client *http.Client, proxied bool) pacedPass {
	p := pacedPass{source: "linkedin", bothEnds: true, interval: 2 * time.Second, maxPerRun: 300}
	attempts, timeout := 1, probeTimeout
	if proxied {
		// The fetch tier retries a stalled exit itself (up to ~40 s each); a shorter deadline here
		// would cancel that recovery and turn it into an uncertain verdict.
		p.interval, p.workers, attempts, timeout = time.Second, 2, 6, linkedInProxyTimeout
		p.maxPerRun = int(worker.EnvInt32OrDefault("LINKEDIN_LIVENESS_MAX_PER_RUN", 6000))
		p.refusalPause, p.refusalLimit = time.Minute, 3
	}
	p.check = func(ctx context.Context, c candidate) pacedVerdict {
		id := sources.LinkedInPostingID(c.url)
		if id == "" {
			return pacedVerdict{verdict: liveness.Uncertain}
		}
		var v pacedVerdict
		for range attempts {
			if v = linkedInProbe(ctx, client, id, timeout); !v.refused {
				break
			}
		}
		return v
	}
	return p
}

func linkedInProbe(ctx context.Context, client *http.Client, id string, timeout time.Duration) pacedVerdict {
	unknown := pacedVerdict{verdict: liveness.Uncertain}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, linkedInGuestPosting+id, nil)
	if err != nil {
		return unknown
	}
	req.Header.Set("User-Agent", liveness.UserAgent)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := client.Do(req)
	if err != nil {
		return unknown
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests, 999:
		unknown.refused = true
		return unknown
	case http.StatusNotFound, http.StatusGone:
		// Only the posting's own URL answering gone counts; a redirect elsewhere proves nothing.
		if resp.Request.URL.String() == linkedInGuestPosting+id {
			return pacedVerdict{verdict: liveness.Expired, reason: "linkedin_post_gone"}
		}
		return unknown
	default:
		return unknown
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil || len(body) > 2<<20 {
		return unknown
	}
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return unknown
	}
	job, err := sources.LinkedInPosting(root, resp.Request.URL.String(), id)
	if err != nil {
		return unknown
	}
	if job.Removed {
		return pacedVerdict{verdict: liveness.Expired, reason: "linkedin_post_closed", stated: true}
	}
	return pacedVerdict{verdict: liveness.Live}
}
