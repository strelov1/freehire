package sources

import (
	"context"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// arbeitsagentur adapts the Bundesagentur für Arbeit (Germany's federal employment agency) job
// board. Its jobsuche-service search API is reachable keyless with the well-known public
// X-API-Key "jobboerse-jobsuche"; postings are enumerated by professional field (berufsfeld),
// carried as the board file entry's board. The search payload has no description, so it is
// fetched from the same service's per-posting jobdetails endpoint (keyed by the base64 of the
// posting's own referenznummer), once per posting the catalogue lacks. Postings re-listed from
// other boards carry an externeURL and are left out — only the agency's own first-party postings
// are kept. Multi-company (company per posting), board-based. See providers/arbeitsagentur.md.
type arbeitsagentur struct {
	http         arbeitsagenturHTTP
	maxNewPerRun int
}

// arbeitsagenturHTTP is the transport arbeitsagentur needs: a keyed JSON GET, used for both the
// paginated search and the per-posting detail fetch.
type arbeitsagenturHTTP interface {
	GetJSONWithHeaders(ctx context.Context, url string, headers map[string]string, v any) error
}

const (
	arbeitsagenturSearchURL = "https://rest.arbeitsagentur.de/jobboerse/jobsuche-service/pc/v6/jobs"
	// arbeitsagenturDetailAPIURL is the JSON detail endpoint, keyed by base64(referenznummer).
	arbeitsagenturDetailAPIURL = "https://rest.arbeitsagentur.de/jobboerse/jobsuche-service/pc/v4/jobdetails/"
	// arbeitsagenturDetailPageURL is the public SSR page a posting's own URL points at — distinct
	// from arbeitsagenturDetailAPIURL, which this adapter reads instead of scraping that page.
	arbeitsagenturDetailPageURL = "https://www.arbeitsagentur.de/jobsuche/jobdetail/"
	arbeitsagenturAPIKey        = "jobboerse-jobsuche"
	arbeitsagenturPageSize      = 100
	// arbeitsagenturMaxResults is the API's depth cap: a page past it answers 400.
	arbeitsagenturMaxResults = 10000
	// arbeitsagenturMaxNewPerRun bounds one field's detail reads in a run. After some 2,800 details in
	// a row the exchange answers an address 403 for minutes; the four fields together stay at 2,000.
	arbeitsagenturMaxNewPerRun   = 500
	arbeitsagenturDeadlineMargin = 5 * time.Minute
)

// NewArbeitsagentur builds the Arbeitsagentur adapter over the given client.
func NewArbeitsagentur(c arbeitsagenturHTTP) Source {
	return arbeitsagentur{http: c, maxNewPerRun: arbeitsagenturMaxNewPerRun}
}

func (arbeitsagentur) Provider() string { return "arbeitsagentur" }

// A field is walked to the end its own total states, and a walk that fails, comes up short or
// passes the depth cap fails the board, so a stored posting no finished walk names is gone.
func (arbeitsagentur) FullBoardListing() {}

// arbeitsagenturSearch is one search-API page.
type arbeitsagenturSearch struct {
	Ergebnisliste []arbeitsagenturPosting `json:"ergebnisliste"`
	MaxErgebnisse int                     `json:"maxErgebnisse"`
}

// arbeitsagenturPosting is one search result. ExterneURL is present when the posting is
// re-listed from another board; such postings are dropped. Homeofficemoeglich says home office
// is POSSIBLE; the share of it, when the employer states one, is only on the detail (see
// arbeitsagenturWorkMode).
type arbeitsagenturPosting struct {
	Referenznummer              string                   `json:"referenznummer"`
	StellenangebotsTitel        string                   `json:"stellenangebotsTitel"`
	Firma                       string                   `json:"firma"`
	Stellenlokationen           []arbeitsagenturLokation `json:"stellenlokationen"`
	DatumErsteVeroeffentlichung string                   `json:"datumErsteVeroeffentlichung"`
	ExterneURL                  string                   `json:"externeURL"`
	Homeofficemoeglich          bool                     `json:"homeofficemoeglich"`
}

// arbeitsagenturLokation is one entry of a posting's (possibly multi-site) location list.
type arbeitsagenturLokation struct {
	Adresse arbeitsagenturAdresse `json:"adresse"`
}

type arbeitsagenturAdresse struct {
	Ort    string `json:"ort"`
	Region string `json:"region"`
	Land   string `json:"land"`
}

// arbeitsagenturDetail is the jobdetails endpoint's response — only the fields this adapter
// needs. Homeofficeprozent is set only when the posting's homeofficetyp is ANGABE_IN_PROZENT;
// the other value, NACH_VEREINBARUNG ("by arrangement"), states no share.
type arbeitsagenturDetail struct {
	StellenangebotsBeschreibung string `json:"stellenangebotsBeschreibung"`
	Homeofficeprozent           int    `json:"homeofficeprozent"`
}

// description is the sanitized posting body. The Stellenbeschreibung is plain text (newline
// paragraphs, no markup), so it goes through plainTextToHTML — as djinni/lumenalta do — to rebuild
// paragraph structure rather than collapsing into one block when rendered.
func (d arbeitsagenturDetail) description() string {
	return sanitizeHTML(plainTextToHTML(d.StellenangebotsBeschreibung))
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (a arbeitsagentur) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return a.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew walks a field's whole listing, refreshes the postings already stored and reads the
// details of up to maxNewPerRun others. They are a random sample, so repeated runs reach every
// posting, also under INGEST_REFETCH_ALL, where each run finds the whole field unread again.
func (a arbeitsagentur) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	postings, err := a.list(ctx, e.Board)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{Provider: "arbeitsagentur", Noun: "posting", Plural: "postings", Unit: "postings",
		MaxNewPerRun: a.maxNewPerRun, Workers: defaultDetailWorkers, Deadline: arbeitsagenturDeadlineMargin, DeferIdentities: true},
		postings, seen, DetailGate{},
		func(unseen []arbeitsagenturPosting) {
			rand.Shuffle(len(unseen), func(i, j int) { unseen[i], unseen[j] = unseen[j], unseen[i] }) //nolint:gosec // Only selects which postings to crawl this run.
		},
		arbeitsagenturBaseJob,
		func(p arbeitsagenturPosting) any { return p.Referenznummer }, a.detail)
}

// list returns every open first-party posting of a professional field. Pages are answered by index
// copies that differ a little: the stated total moves by a posting or two and postings of one
// publication date change places, so a whole walk comes out a little short of the highest total
// (0.33% at most in twelve). One page is at least 1% of any field the API can page through, so a
// walk that misses 1% is incomplete.
func (a arbeitsagentur) list(ctx context.Context, field string) ([]arbeitsagenturPosting, error) {
	var kept []arbeitsagenturPosting
	named := map[string]bool{}
	rows, total := 0, 0
	for page := 1; ; page++ {
		var resp arbeitsagenturSearch
		if err := a.http.GetJSONWithHeaders(ctx, arbeitsagenturListURL(field, page), arbeitsagenturHeaders(), &resp); err != nil {
			return nil, fmt.Errorf("arbeitsagentur: search board %q page %d: %w", field, page, err)
		}
		for _, p := range resp.Ergebnisliste {
			if p.Referenznummer == "" || named[p.Referenznummer] {
				continue
			}
			named[p.Referenznummer] = true
			if strings.TrimSpace(p.ExterneURL) == "" { // first-party only
				kept = append(kept, p)
			}
		}
		rows += len(resp.Ergebnisliste)
		total = max(total, resp.MaxErgebnisse)
		if total > arbeitsagenturMaxResults {
			return nil, fmt.Errorf("arbeitsagentur: board %q holds %d postings, the API pages through %d", field, total, arbeitsagenturMaxResults)
		}
		if len(resp.Ergebnisliste) == arbeitsagenturPageSize && rows < total {
			continue
		}
		if rows == 0 && total == 0 {
			return nil, nil // the field is empty
		}
		if total == 0 || len(named)*100 <= total*99 {
			return nil, fmt.Errorf("arbeitsagentur: board %q named %d postings of the stated %d", field, len(named), total)
		}
		return kept, nil
	}
}

// arbeitsagenturListURL is one page of a field's first-party postings, newest first.
func arbeitsagenturListURL(field string, page int) string {
	q := url.Values{}
	q.Set("berufsfeld", field)
	q.Set("externestellenboersen", "false")
	q.Set("size", strconv.Itoa(arbeitsagenturPageSize))
	q.Set("page", strconv.Itoa(page))
	return arbeitsagenturSearchURL + "?" + q.Encode()
}

// arbeitsagenturBaseJob is the Job a search result alone supports.
func arbeitsagenturBaseJob(p arbeitsagenturPosting) Job {
	return Job{
		ExternalID: p.Referenznummer,
		URL:        arbeitsagenturDetailPageURL + p.Referenznummer,
		Title:      strings.TrimSpace(p.StellenangebotsTitel),
		Company:    strings.TrimSpace(p.Firma),
		Location:   arbeitsagenturLocation(p.Stellenlokationen),
		PostedAt:   arbeitsagenturDate(p.DatumErsteVeroeffentlichung),
	}
}

// detail reads one posting from the jobdetails endpoint, keyed by the base64 of its own
// referenznummer. ok=false with a nil error is the agency's answer that the posting is gone.
func (a arbeitsagentur) detail(ctx context.Context, p arbeitsagenturPosting) (Job, bool, error) {
	var d arbeitsagenturDetail
	u := arbeitsagenturDetailAPIURL + base64.StdEncoding.EncodeToString([]byte(p.Referenznummer))
	if err := a.http.GetJSONWithHeaders(ctx, u, arbeitsagenturHeaders(), &d); err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		return Job{}, false, err
	}
	j := arbeitsagenturBaseJob(p)
	j.Description = d.description()
	j.WorkMode = arbeitsagenturWorkMode(p.Homeofficemoeglich, d.Homeofficeprozent)
	j.Remote = j.WorkMode == "remote"
	return j, true, nil
}

// arbeitsagenturWorkMode maps the home-office flag and the detail's stated share to a work mode.
// homeofficemoeglich means home office is POSSIBLE at a posting that names an on-site location:
// German ads list it as a benefit, which is hybrid, so only a stated 100% is remote. No home
// office maps to nothing rather than onsite: an unset form field cannot be told from a choice.
func arbeitsagenturWorkMode(homeOffice bool, percent int) string {
	switch {
	case !homeOffice:
		return ""
	case percent >= 100:
		return "remote"
	default:
		return "hybrid"
	}
}

// arbeitsagenturHeaders is the X-API-Key header both the search and detail requests carry.
func arbeitsagenturHeaders() map[string]string {
	return map[string]string{"X-API-Key": arbeitsagenturAPIKey}
}

// arbeitsagenturLocation joins the non-empty parts of a posting's first location entry,
// dropping the literal "null" the API emits for absent fields. A posting may list several
// sites; only the first is surfaced, matching what the old single-location API exposed.
func arbeitsagenturLocation(locs []arbeitsagenturLokation) string {
	if len(locs) == 0 {
		return ""
	}
	o := locs[0].Adresse
	parts := make([]string, 0, 3)
	for _, s := range []string{o.Ort, o.Region, o.Land} {
		if s = strings.TrimSpace(s); s != "" && s != "null" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

// arbeitsagenturDate parses the "2006-01-02" publish date.
func arbeitsagenturDate(s string) *time.Time {
	return parseDate(strings.TrimSpace(s))
}
