package search

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// JobWriters are the HTTP targets for a worker that updates the live jobs index.
// Only a SearchDB pilot has a second writer. API reads are configured independently.
type JobWriters struct {
	Primary  *Client
	Rollback *Client
	Facets   *FacetdClient
}

// CheckRollbackConfig reports the settings NewJobWriters would refuse. It sends
// nothing, so call it before the first request that carries the key.
func CheckRollbackConfig(primaryURL, primaryKey string) error {
	_, _, err := rollbackMirror(primaryURL, primaryKey)
	return err
}

// rollbackMirror returns the mirror's address and key, both empty when it is off.
func rollbackMirror(primaryURL, primaryKey string) (target, key string, err error) {
	switch os.Getenv("FREEHIRE_SEARCHDB_ROLLBACK") {
	case "", "0":
		return "", "", nil
	case "1":
	default:
		return "", "", errors.New("FREEHIRE_SEARCHDB_ROLLBACK must be 0 or 1")
	}
	if !SearchDBEnabled() {
		return "", "", errors.New("rollback mirror requires FREEHIRE_SEARCHDB=1")
	}
	target, key = os.Getenv("MEILI_ROLLBACK_URL"), os.Getenv("MEILI_ROLLBACK_KEY")
	primary, mirror := drainEndpoint(primaryURL), drainEndpoint(target)
	if primary == "" || mirror == "" || primary == mirror {
		return "", "", errors.New("MEILI_URL and MEILI_ROLLBACK_URL must be distinct trusted HTTP(S) origins")
	}
	if key == primaryKey || !validDrainKey(key) || !validDrainKey(primaryKey) {
		return "", "", errors.New("MEILI_MASTER_KEY and MEILI_ROLLBACK_KEY must be distinct nonempty tokens")
	}
	return target, key, nil
}

// NewJobWriters checks the rollback target. Call it before writing to both
// engines or claiming a queue entry.
// Keep the regular single-engine path free of startup I/O.
func NewJobWriters(ctx context.Context, primaryURL, primaryKey string) (*JobWriters, error) {
	target, key, err := rollbackMirror(primaryURL, primaryKey)
	if err != nil {
		return nil, err
	}
	if target == "" {
		return &JobWriters{Primary: NewClient(primaryURL, primaryKey)}, nil
	}
	// Check authenticated Meili metadata before taking a claim. A second
	// address for the SearchDB adapter cannot answer the version request.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := verifyRollbackMeili(ctx, strings.TrimSuffix(target, "/"), key); err != nil {
		return nil, err
	}
	r := &JobWriters{Primary: newConfirmedWriter(primaryURL, primaryKey), Rollback: newConfirmedWriter(target, key)}
	if raw := os.Getenv("FACETD_ROLLBACK_URL"); raw != "" {
		endpoint := drainEndpoint(raw)
		if endpoint == "" || endpoint == drainEndpoint(primaryURL) || endpoint == drainEndpoint(target) {
			return nil, errors.New("FACETD_ROLLBACK_URL must be a distinct trusted HTTP(S) origin")
		}
		c := newConfirmedFacetdWriter(raw)
		ready, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		if err := c.Ready(ready); err != nil {
			return nil, errors.New("cannot verify rollback facetd readiness at FACETD_ROLLBACK_URL")
		}
		r.Facets = c
	}
	return r, nil
}

// The target is the operator-supplied origin validated by drainEndpoint.
func verifyRollbackMeili(ctx context.Context, target, key string) error {
	var version struct{ PkgVersion string }
	var features struct{ EditDocumentsByFunction bool }
	httpClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var jobs struct{ UID, PrimaryKey string }
	var stats struct{ NumberOfDocuments int64 }
	get := func(path string, out any) bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target+path, nil) // #nosec G704 -- validated operator origin and fixed metadata paths only
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := httpClient.Do(req) // #nosec G704 -- same operator origin, redirects disabled
		if err != nil {
			return false
		}
		defer res.Body.Close()
		return res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) == nil
	}
	if !get("/version", &version) || version.PkgVersion == "" ||
		!get("/indexes/jobs", &jobs) || jobs.UID != "jobs" || jobs.PrimaryKey != "id" ||
		!get("/indexes/jobs/stats", &stats) || stats.NumberOfDocuments <= 0 {
		return errors.New("cannot verify rollback Meilisearch version, credentials and populated jobs index")
	}
	if !get("/experimental-features", &features) || !features.EditDocumentsByFunction {
		return errors.New("rollback Meilisearch requires editDocumentsByFunction for closure and duplicate markers")
	}
	return nil
}

func validDrainKey(key string) bool {
	return len(key) > 0 && len(key) < 4096 && strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) < 0
}

// Reject credentials in URLs, alternate paths and public plaintext listeners.
// Collapse loopback aliases and default ports for the collision check.
func drainEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return ""
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.Zone() != "" || addr.IsUnspecified() || addr.IsMulticast() {
			return ""
		}
		switch {
		case addr.IsLoopback():
			host = "localhost"
		case addr.IsPrivate() || u.Scheme == "https":
			host = addr.String()
		default:
			return ""
		}
	} else if host != "localhost" && u.Scheme == "http" {
		return ""
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return ""
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// SetViewCounts updates existing documents only. Both sides receive the same
// absolute totals, even if one write fails.
func (w *JobWriters) SetViewCounts(ctx context.Context, counts map[int64]int64) error {
	err := w.Primary.SetViewCounts(ctx, counts)
	if w.Rollback == nil {
		return err
	}
	return errors.Join(err, w.Rollback.SetViewCounts(ctx, counts))
}

// ExpireFresh uses one cutoff for both engines and returns the primary count.
func (w *JobWriters) ExpireFresh(ctx context.Context, now time.Time) (int64, error) {
	n, err := w.Primary.ExpireFresh(ctx, now)
	if w.Rollback == nil {
		return n, err
	}
	_, mirrorErr := w.Rollback.ExpireFresh(ctx, now)
	return n, errors.Join(err, mirrorErr)
}
