package sources

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/platform/json"
)

// hirebridge adapts HireBridge-powered career centers (recruit.hirebridge.com), an ASP.NET
// applicant-tracking platform whose every tenant career site is served from the same host under
// ?cid=<numeric company id>: the listing is /v3/CareerCenter/v2/ and each posting is
// /v3/CareerCenter/v2/details.aspx?cid=<board>&jid=<id>&locvalue=<location id>.
//
// The career-center pages are served by an Azure Front Door WAF that refuses the datacenter IP
// (403) on anything but the pages themselves, but the JSON API they load over XHR lives on its
// own host and answers plainly: GET https://hbapi.hirebridge.com/careercenter/v2/GetJobListings
// ?cid=<board>&language=&nodesc=1 lists every open posting (Applause's 4,339 in one response),
// and GET .../GetJobsWithDetails?cid=<board>&jid=<id>&locvalue=<loc>&language= carries the full
// HTML description. Both bodies are JSON-encoded a SECOND time — an ASP.NET layer quotes the
// JSON payload as a string inside an outer JSON document — so they are decoded twice. Both
// verified live 2026-12-04 (cid=7866 Applause, cid=7645; re-reads consecutive).
//
// The listing carries dates (createdate "11/9/2026", M/D/YYYY) and a busunitname department, but
// no description body; the detail hydrates unseen postings only, so this is a HydratingSource.
type hirebridge struct {
	http hirebridgeHTTP
}

// hirebridgeAPIBase is HireBridge's public careers API host, the one the career-center pages
// call over XHR. The recruit host's own API paths sit behind the WAF; this host does not.
const hirebridgeAPIBase = "https://hbapi.hirebridge.com/careercenter/v2"

const (
	// hirebridgeListURL lists a company's open postings. nodesc=1 keeps the listing light
	// (without it one posting per response came back); the adapter does not page.
	hirebridgeListURL = hirebridgeAPIBase + "/GetJobListings?cid=%s&language=&nodesc=1"
	// hirebridgeDetailURL is one posting's full detail. locvalue and language are optional;
	// they are sent the way the posting's own URL carries them.
	hirebridgeDetailURL = hirebridgeAPIBase + "/GetJobsWithDetails?cid=%s&jid=%s&locvalue=%s&language="
	// hirebridgeDateLayout is the M/D/YYYY date the listing's createdate carries.
	hirebridgeDateLayout = "1/2/2006"
)

// hirebridgeHTTP is the transport the adapter needs: the GET listing and the GET detail.
type hirebridgeHTTP interface {
	JSONGetter
}

// NewHirebridge builds the HireBridge adapter over the given HTTP client.
func NewHirebridge(c hirebridgeHTTP) Source { return hirebridge{http: c} }

func (hirebridge) Provider() string { return "hirebridge" }

// hirebridgeListing is one listing row. The fields the platform states in structured form are
// mapped; the nested joblist/location objects are platform internals the adapter does not read.
type hirebridgeListing struct {
	JobListID   string `json:"joblistid"`
	JobTitle    string `json:"jobtitle"`
	CompanyID   string `json:"companyid"`
	CompanyName string `json:"companyname"`
	Locations   string `json:"locations"`
	CountryCode string `json:"jobloccountry"`
	CountryName string `json:"jobloccountryname"`
	JobTypeName string `json:"jobtypename"`
	Department  string `json:"busunitname"`
	JobLoc      string `json:"jobloc"`
	// CreateDate is the posting's publish date, spelled "11/9/2026".
	CreateDate string `json:"createdate"`
	// Description is empty in a nodesc=1 listing; the detail carries the body.
	Description string `json:"description"`
	ApplyURL    string `json:"applyurl"`
}

// hirebridgeDetail is the slice of the detail response the adapter reads. It repeats the
// listing's fields and adds the description body.
type hirebridgeDetail struct {
	JobTitle    string `json:"jobtitle"`
	Locations   string `json:"locations"`
	Description string `json:"description"`
	ApplyURL    string `json:"applyurl"`
}

// hirebridgeEnvelope decodes the double-encoded JSON body: the API answers with a JSON string
// whose contents are themselves a JSON document (verified live on both endpoints).
type hirebridgeEnvelope json.RawMessage

func (e *hirebridgeEnvelope) UnmarshalJSON(b []byte) error {
	var inner string
	if err := json.Unmarshal(b, &inner); err == nil && inner != "" {
		*e = hirebridgeEnvelope(inner)
		return nil
	}
	*e = hirebridgeEnvelope(b)
	return nil
}

// Fetch lists the board's open postings. Kept as the fallback for callers that do not drive
// hydration; FetchNew is the hydrating path used by ingest. HireBridge states no closure flag
// anywhere in its API, so a posting that leaves the listing closes through the unseen sweep.
func (s hirebridge) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	rows, err := s.list(ctx, e.Board)
	if err != nil {
		return nil, err
	}
	var jobs []Job
	for _, p := range rows {
		if job, ok := p.toJob(); ok {
			jobs = append(jobs, job)
		}
	}
	return jobs, nil
}

// FetchNew is the hydrating crawl: it lists the board, then fetches a posting's detail (the
// description the listing omits) only for a posting the catalogue does not already have. A seen
// posting yields the list-only job as a liveness refresh; an unseen posting whose detail fails
// still ingests list-only, so one dead detail never drops a live posting. When it asked for at
// least one detail and none answered, the crawl fails (see AGENT-REFERENCE.md, "A crawl that
// reads nothing of what it listed must fail").
func (s hirebridge) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	rows, err := s.list(ctx, e.Board)
	if err != nil {
		return nil, err
	}
	var asked, answered atomic.Int64
	jobs := fetchDetails(rows, defaultDetailWorkers, func(p hirebridgeListing) (Job, bool) {
		base, ok := p.toJob()
		if !ok {
			return Job{}, false
		}
		if seen(base.ExternalID) {
			// Already ingested: refresh liveness only, no detail request — a content-less
			// re-upsert would re-derive its facets from an empty description.
			base.SeenRefresh = true
			return base, true
		}
		asked.Add(1)
		d, found, err := s.detail(ctx, e.Board, p)
		if err != nil {
			return base, true
		}
		answered.Add(1)
		if found {
			hydrateHirebridge(&base, d)
		}
		return base, true
	})
	if n := asked.Load(); n > 0 && answered.Load() == 0 {
		return nil, fmt.Errorf("hirebridge: board %s: requested %d posting details and none answered", e.Board, n)
	}
	return jobs, nil
}

// list fetches the board's whole open-posting listing. A cid that exists but has no open
// postings answers an empty array; an unknown one answers the same, so the quiet-board case
// and the unknown-board case read alike (the catalogue is the authority on what exists).
func (s hirebridge) list(ctx context.Context, board string) ([]hirebridgeListing, error) {
	var env hirebridgeEnvelope
	if err := s.http.GetJSON(ctx, fmt.Sprintf(hirebridgeListURL, board), &env); err != nil {
		return nil, fmt.Errorf("hirebridge: listing %s: %w", board, err)
	}
	var rows []hirebridgeListing
	if err := json.Unmarshal(env, &rows); err != nil {
		return nil, fmt.Errorf("hirebridge: listing %s: decode: %w", board, err)
	}
	return rows, nil
}

// detail fetches one posting's full detail. err means the detail could not be read; found=false
// with a nil err means the API answered but holds no such posting (an unknown jid answers []).
// Either way the caller keeps the list-only job rather than dropping the posting.
func (s hirebridge) detail(ctx context.Context, board string, p hirebridgeListing) (d hirebridgeDetail, found bool, err error) {
	var env hirebridgeEnvelope
	url := fmt.Sprintf(hirebridgeDetailURL, board, p.JobListID, p.JobLoc)
	if err := s.http.GetJSON(ctx, url, &env); err != nil {
		return hirebridgeDetail{}, false, err
	}
	var rows []hirebridgeDetail
	if err := json.Unmarshal(env, &rows); err != nil {
		return hirebridgeDetail{}, false, err
	}
	if len(rows) == 0 {
		return hirebridgeDetail{}, false, nil
	}
	return rows[0], true, nil
}

// externalID is the posting's stable identity: the company id and the posting's own
// joblistid, the two parts the platform's canonical details.aspx URL carries.
func (p hirebridgeListing) externalID() string {
	return p.CompanyID + "_" + p.JobListID
}

// toJob maps a listing row to a Job (no description — detail hydration fills it). Company is
// the company name the listing states on every row (Applause, not "7866"), so the board's
// display name needs no placeholder.
func (p hirebridgeListing) toJob() (Job, bool) {
	if p.JobListID == "" || p.CompanyID == "" || p.JobTitle == "" {
		return Job{}, false
	}
	job := Job{
		ExternalID: p.externalID(),
		URL: fmt.Sprintf(
			"https://recruit.hirebridge.com/v3/CareerCenter/v2/details.aspx?cid=%s&jid=%s&locvalue=%s&language=",
			p.CompanyID, p.JobListID, p.JobLoc),
		Title:     strings.TrimSpace(p.JobTitle),
		Company:   strings.TrimSpace(p.CompanyName),
		Location:  strings.TrimSpace(p.Locations),
		PostedAt:  parseLayout(hirebridgeDateLayout, p.CreateDate),
		Team:      strings.TrimSpace(p.Department),
		Countries: countryFromCode(p.CountryCode),
	}
	if p.ApplyURL != "" {
		job.ApplyMethod = ApplyExternal
		job.ExternalApplyURL = p.ApplyURL
	} else {
		job.ApplyMethod = ApplyOnSite
	}
	if et := hirebridgeEmploymentType(p.JobTypeName); et != "" {
		job.EmploymentType = et
	}
	return job, true
}

// hydrateHirebridge folds the detail's content into the list-only job: the sanitized HTML
// description and the detail's own (fresher) structured fields.
func hydrateHirebridge(job *Job, d hirebridgeDetail) {
	job.Description = sanitizeHTML(d.Description)
	if t := strings.TrimSpace(d.JobTitle); t != "" {
		job.Title = t
	}
	if l := strings.TrimSpace(d.Locations); l != "" {
		job.Location = l
	}
}

// hirebridgeEmploymentType maps HireBridge's jobtypename picklist onto
// vocab.EmploymentTypeValues. The picklist's spellings are the employer's free text (observed
// "Intern", "Full time", "Part time"), so match whole words — "Internal transfer" and "Partner"
// are not internships or part-time work; anything else leaves the field unset for the
// pipeline's dictionaries rather than guessing.
func hirebridgeEmploymentType(t string) string {
	words := strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) })
	has := func(terms ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(terms, w) })
	}
	switch {
	case has("intern", "internship"):
		return "internship"
	case has("part", "parttime"):
		return "part_time"
	case has("contract", "contractor", "temporary", "temp"):
		return "contract"
	case has("full", "fulltime"):
		return "full_time"
	default:
		return ""
	}
}

// compile-time guard that the employment-type mapping only emits vocabulary values.
var hirebridgeEmploymentTypes = []string{"full_time", "part_time", "contract", "internship"}

var _ = func() bool {
	for _, v := range hirebridgeEmploymentTypes {
		if !slices.Contains(vocab.EmploymentTypeValues, v) {
			panic("hirebridge: employment type outside vocabulary: " + v)
		}
	}
	return true
}()
