package jobremoval

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// cloudflareAPI is the Cloudflare API base; a constant, so the purge never dials a caller's host.
const cloudflareAPI = "https://api.cloudflare.com/client/v4"

// cloudflarePurger purges a posting's pages from the Cloudflare cache by prefix. The zone
// caches anonymous HTML for a day, and a purge of the exact URL has been seen to leave the page
// served from cache, while a prefix purge clears it at once.
type cloudflarePurger struct {
	zoneID, token, host string
	base                string
	http                *http.Client
}

// PurgerFromEnv reads CLOUDFLARE_ZONE_ID, CLOUDFLARE_PURGE_TOKEN (a token with Cache Purge on the
// zone) and the site host from FRONTEND_ORIGIN. Without all three it returns nil: no purging.
func PurgerFromEnv() Purger {
	zone, token := strings.TrimSpace(os.Getenv("CLOUDFLARE_ZONE_ID")), strings.TrimSpace(os.Getenv("CLOUDFLARE_PURGE_TOKEN"))
	origin, err := url.Parse(strings.TrimSpace(os.Getenv("FRONTEND_ORIGIN")))
	if zone == "" || token == "" || err != nil || origin.Host == "" {
		return nil
	}
	return &cloudflarePurger{zoneID: zone, token: token, host: origin.Host, base: cloudflareAPI,
		http: &http.Client{Timeout: 10 * time.Second}}
}

// PurgeJob purges every page under /jobs/<slug> (the page, its subpages, its OG image).
func (p *cloudflarePurger) PurgeJob(ctx context.Context, slug string) error {
	body, err := json.Marshal(map[string][]string{"prefixes": {p.host + "/jobs/" + slug}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/zones/"+url.PathEscape(p.zoneID)+"/purge_cache", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err := json.Unmarshal(raw, &out); err != nil || resp.StatusCode != http.StatusOK || !out.Success {
		return fmt.Errorf("cloudflare purge: status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}
