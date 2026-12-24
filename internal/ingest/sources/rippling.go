package sources

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
)

// The Rippling public ATS board API answers on two hosts with the same paths and JSON.
// `ats.rippling.com` is a superset of the legacy one: it also serves boards created on
// Rippling's newer ATS, which the legacy host answers 404 for. The legacy host is read only
// when the first one refuses us (see providers/rippling.md).
const (
	ripplingBaseURL       = "https://ats.rippling.com/api/v1/board"
	ripplingLegacyBaseURL = "https://api.rippling.com/platform/api/ats/v1/board"
)

// rippling adapts the Rippling public ATS board API. Its list endpoint carries no
// description, so it fetches each posting's detail (bounded-concurrency) to assemble the
// body, like the SmartRecruiters adapter.
type rippling struct {
	http JSONGetter
}

// NewRippling builds the Rippling adapter over the given HTTP client.
func NewRippling(c JSONGetter) Source { return rippling{http: c} }

func (rippling) Provider() string { return "rippling" }

// ripplingPosting is one item from the board list (no description here).
type ripplingPosting struct {
	UUID         string `json:"uuid"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	WorkLocation struct {
		Label string `json:"label"`
	} `json:"workLocation"`
}

func (r rippling) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	baseURL, postings, err := r.listBoard(ctx, e.Board)
	if err != nil {
		return nil, fmt.Errorf("rippling: list board %s: %w", e.Board, err)
	}

	// Each posting's description comes from its own detail request, fanned out under a
	// bounded worker pool.
	return fetchDetails(postings, defaultDetailWorkers, func(p ripplingPosting) (Job, bool) {
		return r.detail(ctx, baseURL, e, p)
	}), nil
}

// listBoard lists the board's postings and returns the API root that served them. The details
// are read from that root too, so a host that refuses us costs one request per board rather
// than one per posting.
func (r rippling) listBoard(ctx context.Context, board string) (string, []ripplingPosting, error) {
	postings, err := r.list(ctx, ripplingBaseURL, board)
	if !ripplingRefused(err) {
		return ripplingBaseURL, postings, err
	}
	postings, legacyErr := r.list(ctx, ripplingLegacyBaseURL, board)
	// Neither case below is the board's end: the legacy host lacks the newer ATS's boards, and it
	// may be switched off itself. What it said stays out of the error, where cmd/quality-audit
	// would read it as a gone board (goneEvidence).
	var dnsErr *net.DNSError
	switch {
	case isGone(legacyErr):
		return "", nil, fmt.Errorf("%w; not on the legacy host", err)
	case errors.As(legacyErr, &dnsErr) && dnsErr.IsNotFound:
		return "", nil, fmt.Errorf("%w; the legacy host does not resolve", err)
	}
	return ripplingLegacyBaseURL, postings, legacyErr
}

func (r rippling) list(ctx context.Context, baseURL, board string) ([]ripplingPosting, error) {
	var postings []ripplingPosting
	err := r.http.GetJSON(ctx, fmt.Sprintf("%s/%s/jobs", baseURL, board), &postings)
	return postings, err
}

// ripplingRefused reports that a host turned this client away. A plain 429 is not that: it asks
// for a slower pace, which the shared client's host hold keeps.
func ripplingRefused(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Challenge)
}

// detail fetches one posting's detail and maps it to a Job. A posting the platform reports
// gone is dropped (ok=false); one this crawl could not read is marked unreadable, so a host
// that lists a board and refuses its details does not read as a board taken down.
func (r rippling) detail(ctx context.Context, baseURL string, e CompanyEntry, p ripplingPosting) (Job, bool) {
	url := fmt.Sprintf("%s/%s/jobs/%s", baseURL, e.Board, p.UUID)

	var d struct {
		CreatedOn   string `json:"createdOn"`
		Description struct {
			Role string `json:"role"` // company is boilerplate, not the role — excluded
		} `json:"description"`
	}
	if err := r.http.GetJSON(ctx, url, &d); err != nil {
		if detailUnreadable(err) {
			return unreadableDetail(p.UUID, p.URL, e.Company), true
		}
		return Job{}, false
	}

	return Job{
		ExternalID:  p.UUID,
		URL:         p.URL,
		Title:       p.Name,
		Company:     e.Company,
		Location:    p.WorkLocation.Label,
		Description: sanitizeHTML(d.Description.Role),
		Remote:      isRemote(p.WorkLocation.Label),
		PostedAt:    parseRFC3339(d.CreatedOn),
	}, true
}
