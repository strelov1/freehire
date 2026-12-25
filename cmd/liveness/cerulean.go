package main

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/job/outboundurl"
	"github.com/strelov1/freehire/internal/platform/json"
)

const ceruleanJobsAPI = "https://ceruleanjobs.com/api/jobs/"

// Both open and closed pages can return HTTP 200. The listing API states the
// status; absence from search or from the detail endpoint cannot establish closure.
func ceruleanPass(client *http.Client, endpoint string) pacedPass {
	return pacedPass{
		source: "cerulean", interval: time.Second, maxPerRun: 500,
		check: func(ctx context.Context, c candidate) pacedVerdict {
			// The same listing may appear on several keyword boards. Ingest
			// uses its global Cerulean slug as the stored external ID.
			if slug := outboundurl.CeruleanSlug(c.url); slug == "" || slug != c.externalID {
				return pacedVerdict{verdict: liveness.Uncertain}
			}
			return checkCeruleanSlug(ctx, client, endpoint, c.externalID)
		},
	}
}

func checkCeruleanSlug(ctx context.Context, client *http.Client, endpoint, slug string) pacedVerdict {
	unknown := pacedVerdict{verdict: liveness.Uncertain}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+slug, nil)
	if err != nil {
		return unknown
	}
	req.Header.Set("User-Agent", liveness.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return unknown
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return pacedVerdict{verdict: liveness.Uncertain, refused: true}
	}
	if resp.StatusCode != http.StatusOK || resp.Request.URL.String() != req.URL.String() {
		return unknown
	}

	const bodyLimit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, bodyLimit+1))
	if err != nil || len(body) > bodyLimit {
		return unknown
	}
	var listing struct {
		Job struct {
			Slug string `json:"slug"`
		} `json:"job"`
		Status   string `json:"status"`
		CanApply *bool  `json:"canApply"`
	}
	if err := json.Unmarshal(body, &listing); err != nil || listing.Job.Slug != slug || listing.CanApply == nil {
		return unknown
	}
	switch listing.Status {
	case "open":
		// An open posting can lack an application link.
		return pacedVerdict{verdict: liveness.Live}
	case "closed":
		if !*listing.CanApply {
			return pacedVerdict{verdict: liveness.Expired, reason: "cerulean_closed"}
		}
	}
	return unknown
}
