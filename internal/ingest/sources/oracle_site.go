package sources

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"
)

// BoardCanonicalizer is an adapter that can check a candidate board against its platform before
// the catalogue stores it, and return the board id as the platform spells it. A non-nil error
// refuses the candidate (stored as rejected, with the error as the reason). An adapter without a
// transport, or one that cannot reach the platform, must return the board unchanged and nil, unless
// the id alone gives it away: an unanswered check never blocks. boardcatalog.Inserter asks it.
type BoardCanonicalizer interface {
	CanonicalBoard(ctx context.Context, board string) (string, error)
}

// BoardRepeater is an adapter whose platform lets one tenant list the same postings on several
// boards. RepeatedOn returns the live boards that together already list what the candidate lists, and
// none when it lists a posting of its own. An unanswered request never blocks: it returns none.
// boardcatalog.Inserter asks it.
type BoardRepeater interface {
	RepeatedOn(ctx context.Context, board string, live []string) []string
}

var (
	_ BoardCanonicalizer = oracle{}
	_ BoardRepeater      = oracle{}
)

// CanonicalBoard refuses a tenant's test environment (oracleTestHost), then checks the board's site
// against the tenant's own site list. Oracle never rejects an unknown siteNumber: it answers with
// the tenant's default site, so a made-up or brand-named site is an alias that ingests the same jobs
// a second time. Only an ORA_ACTIVE site is accepted, and the id is rewritten to the listed spelling
// (CX_1, not cx_1).
func (o oracle) CanonicalBoard(ctx context.Context, board string) (string, error) {
	b, ok := parseOracleBoardOK(board)
	if !ok {
		return board, nil // a malformed id is Validate's business
	}
	if oracleTestHost(b.host) {
		return "", fmt.Errorf("oracle: %s is a test environment, where an application reaches nobody", b.host)
	}
	if o.http == nil {
		return board, nil // no transport, no site check
	}
	var resp struct {
		Items []struct {
			SiteNumber string `json:"SiteNumber"`
			StatusCode string `json:"StatusCode"`
		} `json:"items"`
		HasMore bool `json:"hasMore"`
	}
	u := fmt.Sprintf("https://%s/hcmRestApi/resources/latest/recruitingCESites?onlyData=true&limit=200", b.host)
	if err := o.http.GetJSON(ctx, u, &resp); err != nil || len(resp.Items) == 0 {
		log.Printf("oracle: %s: site list unavailable (%v); accepting %q unchecked", b.host, err, b.site)
		return board, nil
	}
	for _, s := range resp.Items {
		if strings.EqualFold(s.SiteNumber, b.site) && s.StatusCode == "ORA_ACTIVE" {
			return b.host + "/" + s.SiteNumber, nil
		}
	}
	if resp.HasMore { // shortcut: the list is cut at 200 sites, so absence proves nothing; page it if a tenant ever needs it
		log.Printf("oracle: %s: site list truncated; accepting %q unchecked", b.host, b.site)
		return board, nil
	}
	return "", fmt.Errorf("oracle: site %q is not an active site of %s (Oracle would serve its default site instead)", b.site, b.host)
}

// oracleRepeatSample is how many requisitions of a candidate site RepeatedOn looks up, spread over
// its first and its last page. A site where one posting in ten is its own still passes for a repeat
// one time in eight: most of what it lists is copies.
const oracleRepeatSample = 20

// RepeatedOn looks a sample of the site's requisitions up on the tenant's live sites. Oracle lets a
// tenant publish one list on a site per brand, country or audience; all of them are active sites, so
// CanonicalBoard passes each.
func (o oracle) RepeatedOn(ctx context.Context, board string, live []string) []string {
	b, ok := parseOracleBoardOK(board)
	if !ok || o.http == nil {
		return nil
	}
	var sites []oracleBoard
	for _, l := range live {
		if s, ok := parseOracleBoardOK(l); ok && strings.EqualFold(s.host, b.host) && !strings.EqualFold(s.site, b.site) {
			sites = append(sites, s)
		}
	}
	if len(sites) == 0 {
		return nil
	}
	page, err := o.page(ctx, b, "", 0)
	if err != nil || len(page.RequisitionList) == 0 {
		return nil
	}
	reqs := page.RequisitionList
	// The first page holds the newest postings, and those may all be one brand's.
	if n := min(page.TotalJobsCount, oracleOffsetCap) - oraclePageLimit; n > 0 {
		oldest, err := o.page(ctx, b, "", n)
		if err != nil || len(oldest.RequisitionList) == 0 {
			return nil
		}
		reqs = append(reqs, oldest.RequisitionList...)
	}
	var sample []string
	step := (len(reqs) + oracleRepeatSample - 1) / oracleRepeatSample
	for part := range slices.Chunk(reqs, step) {
		sample = append(sample, part[0].ID)
	}
	on := make([]string, len(sample))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(defaultDetailWorkers)
	for i, id := range sample {
		g.Go(func() error {
			for _, s := range sites {
				if o.lists(ctx, s, id) {
					on[i] = s.host + "/" + s.site
					return nil
				}
			}
			return errors.New("not listed")
		})
	}
	if g.Wait() != nil {
		return nil
	}
	slices.Sort(on)
	return slices.Compact(on)
}

// lists reports whether the site lists the requisition. The detail endpoint cannot tell: it answers
// for any requisition of the tenant, whichever site is asked. The keyword search stays on the site.
func (o oracle) lists(ctx context.Context, b oracleBoard, id string) bool {
	found, err := o.page(ctx, b, ",keyword="+url.QueryEscape(`"`+id+`"`), 0)
	return err == nil && slices.ContainsFunc(found.RequisitionList, func(r oracleRequisition) bool { return r.ID == id })
}

// oracleTestHost reports the host of a tenant's test or development environment. Oracle names it
// after the live one with "-test" or "-dev<n>" added ("egue-dev12.fa.us6.oraclecloud.com",
// "fa-emfh-test-saasfaprod1.fa.ocs.oraclecloud.com"). It answers like a live site, but lists demo
// postings or an old copy of the live ones.
func oracleTestHost(host string) bool {
	label, _, _ := strings.Cut(strings.ToLower(host), ".")
	for _, part := range strings.Split(label, "-")[1:] {
		if env := strings.TrimRight(part, "0123456789"); env == "test" || env == "dev" {
			return true
		}
	}
	return false
}

// parseOracleBoardOK is parseOracleBoard for a caller that leaves the malformed case to Validate.
func parseOracleBoardOK(board string) (oracleBoard, bool) {
	b, err := parseOracleBoard(board)
	return b, err == nil
}
