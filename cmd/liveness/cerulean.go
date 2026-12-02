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

const ceruleanSearchAPI = "https://ceruleanjobs.com/api/search"

// The listing page keeps returning 200 after the job closes. An exact slug search
// covers the entire open index, including jobs outside the ingest keyword pages.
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return unknown
	}
	q := req.URL.Query()
	q.Set("slug", slug)
	q.Set("limit", "1")
	req.URL.RawQuery = q.Encode()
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
	var page struct {
		Total   *int  `json:"total"`
		HasMore *bool `json:"hasMore"`
		Results []struct {
			Slug string `json:"slug"`
		} `json:"results"`
		Warnings []json.RawMessage `json:"warnings"`
	}
	if err := json.Unmarshal(body, &page); err != nil || page.Total == nil || page.Results == nil ||
		page.HasMore == nil || *page.HasMore || len(page.Warnings) != 0 || *page.Total != len(page.Results) {
		return unknown
	}
	switch {
	case *page.Total == 0:
		return pacedVerdict{verdict: liveness.Expired, reason: "cerulean_not_listed"}
	case *page.Total == 1 && page.Results[0].Slug == slug:
		return pacedVerdict{verdict: liveness.Live}
	default:
		return unknown
	}
}
