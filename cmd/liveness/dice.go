package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// diceRemovedNotice is what a removed posting's page says above the similar jobs. The page still
// answers 200, without the JobPosting block; until 2026-12 it answered 410.
const diceRemovedNotice = "Sorry this job is no longer available"

// Dice lists only the last day, so every posting ages into this pass and live ones are read
// again and again: about 72k stale postings on 2026-12-24, half of them removed. Probe them at
// the crawler's pace, oldest first. At 1 req/s 9000 take 2.5 hours, as long as the linkedin pass
// beside it, and two runs a day read the whole pool every four days; DICE_LIVENESS_MAX_PER_RUN
// overrides it.
func dicePass(client *http.Client) pacedPass {
	return pacedPass{
		source:      "dice",
		oldestFirst: true,
		interval:    time.Second,
		maxPerRun:   int(worker.EnvInt32OrDefault("DICE_LIVENESS_MAX_PER_RUN", 9000)),
		check: func(ctx context.Context, c candidate) pacedVerdict {
			return checkDiceLive(ctx, client, c)
		},
	}
}

func checkDiceLive(ctx context.Context, client *http.Client, c candidate) pacedVerdict {
	unknown := pacedVerdict{verdict: liveness.Uncertain}
	// The ingest pipeline namespaces native IDs by board, even for a boardless source.
	id := c.externalID[strings.LastIndex(c.externalID, ":")+1:]
	if _, err := uuid.Parse(id); len(id) != 36 || err != nil {
		return unknown
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.dice.com/job-detail/"+id, nil)
	if err != nil {
		return unknown
	}
	req.Header.Set("User-Agent", liveness.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("liveness: Dice probe %s failed: %v", c.publicSlug, err)
		return unknown
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		unknown.refused = true
		return unknown
	}
	final := resp.Request.URL
	if final.Scheme != req.URL.Scheme || final.Host != req.URL.Host || final.EscapedPath() != req.URL.EscapedPath() {
		return unknown
	}
	switch resp.StatusCode {
	case http.StatusGone:
		// Removed pages can still carry JobPosting markup.
		return pacedVerdict{verdict: liveness.Expired, reason: "http_gone"}
	case http.StatusOK:
		const bodyLimit = 2 << 20
		body, err := io.ReadAll(io.LimitReader(resp.Body, bodyLimit+1))
		if err != nil || len(body) > bodyLimit {
			return unknown
		}
		root, err := html.Parse(bytes.NewReader(body))
		if err != nil {
			return unknown
		}
		// The block first: a live posting's own text may quote the notice.
		if sources.LDJobPosting(root, &struct{}{}) {
			return pacedVerdict{verdict: liveness.Live}
		}
		if bytes.Contains(body, []byte(diceRemovedNotice)) {
			return pacedVerdict{verdict: liveness.Expired, reason: "dice_post_removed", stated: true}
		}
	}
	return unknown
}
