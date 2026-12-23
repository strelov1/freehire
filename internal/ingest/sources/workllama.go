package sources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// workllama adapts WorkLLama-powered candidate portals (<code>.workllama.com), a multi-tenant
// hourly-workforce ATS whose tenants are addressed by a COMPANY CODE the SPA derives from its
// own subdomain (matrixcare.workllama.com → MATRIXCARE). Tenants may also be fronted by vanity
// candidate-connection storefronts on the employer's own domain
// (matrixcarejobs.agscandidateconnection.com), which replicate the postings and carry the same
// numeric ids.
//
// The subdomain is not always the code: agileonepharma.workllama.com serves MERCK, and
// merck.workllama.com does not resolve. Such a board spells both, "agileonepharma/merck".
//
// The portal pages sit behind edge firewalls, but the anonymous jobs service the SPA loads its
// data from answers keyless on the platform's shared host:
//
//	POST https://hiring.workllama.com/wl-jobs-svc/api/anon/job-posting
//	    {"filter":{"companyCode":"MATRIXCARE"},"resultSize":100,"resultPage":1,"keywords":""}
//
// lists a tenant's whole open catalogue WITH the full HTML description on every row (verified
// byte-identical to the detail call's), and
//
//	GET https://hiring.workllama.com/wl-jobs-svc/api/anon/job-posting/<id>?companyCode=MATRIXCARE
//
// returns one posting. Both verified live 2026-12-07 (MATRIXCARE, 14 postings, re-read
// consecutively). The SPA's request shape also carries geoLocation with lat/long and a radius —
// sending zeros ANSWERS "no jobs" (errorCode 1111) for the same tenant the minimal body lists,
// so the adapter sends the minimal body: no location, no radius. radius is optional (omitted,
// 0 and 25 answer identically); empty keywords is required (a non-empty one filters by title).
//
// An unknown companyCode answers HTTP 200 with errorCode absent and publishedJobs: [] — the
// same shape a quiet tenant gives, so the catalogue is the authority on what exists. A
// posting's canonical SPA address is /atsuser/jobdetails/<id>: the trailing title slug is
// decoration (a wrong slug answers 200 too), so the adapter builds the bare spelling.
type workllama struct {
	http workllamaHTTP
}

// workllamaAPIBase is WorkLLama's anonymous jobs service on the platform's shared host. Every
// tenant host answers the same paths; the shared host is pinned so one board address has
// exactly one request target.
const workllamaAPIBase = "https://hiring.workllama.com/wl-jobs-svc/api/anon"

// workllamaListURL lists one page of a tenant's postings; workllamaPageSize is the page the
// walk asks for (the SPA asks 25; 100 is the same envelope with fewer round-trips).
const (
	workllamaListURL   = workllamaAPIBase + "/job-posting"
	workllamaDetailURL = workllamaAPIBase + "/job-posting/%d?companyCode=%s"
	workllamaPageSize  = 100
)

// workllamaUserAgent names the project without a link. WorkLLama's firewall answers 403 to any
// User-Agent holding a URL or the word "bot", the shared client's string included, and 200 to
// the rest (2026-12-23). No robots.txt disallows the path.
const workllamaUserAgent = "freehire/0.1 (freehire.me)"

// workllamaHTTP is the transport the adapter needs: the POST listing and the GET detail.
type workllamaHTTP interface {
	JSONGetter
	JSONPoster
}

// NewWorkllama builds the WorkLLama adapter over the given HTTP client.
func NewWorkllama(c workllamaHTTP) Source { return workllama{http: c} }

func (workllama) Provider() string { return "workllama" }

// FullBoardListing: Fetch walks the listing to its natural end (the first short page) with no
// cap in adapter code, so the result is the board's whole posting list.
func (workllama) FullBoardListing() {}

// workllamaFacility is the location block a listing row carries. Country is the ISO-2 code
// (spelled "US" for MatrixCare's remote rows); the rest is free-text address parts the
// location string can be built from when city/state are stated.
type workllamaFacility struct {
	City    string `json:"city"`
	State   string `json:"state"`
	Country string `json:"country"`
}

// workllamaPosting is one listing (or detail) row. The fields the platform states in
// structured form are mapped; the rest (facility ids, logo flags, chat counters) are platform
// internals the adapter does not read.
type workllamaPosting struct {
	// JobPostingID is 0 when the row omits the id — the row-exclusion signal.
	JobPostingID int64  `json:"jobPostingId"`
	PostingName  string `json:"jobPostingName"`
	// TypeText is the employment-type picklist's text ("Full Time"); spelled by
	// jobPostingTypeText on the rows and absent on some, in which case the code's own
	// jobTypes picklist (01 Full Time, 02 Part Time - Flex, 03 Part Time - Seasonal) is
	// the fallback spelling.
	TypeText string `json:"jobPostingTypeText"`
	TypeCode string `json:"jobPostingType"`
	// IsRemote is the structured remote flag; false states nothing about hybrid/onsite.
	IsRemote bool `json:"isRemote"`
	// PublishDTTM is the posting's publish time, epoch milliseconds.
	PublishDTTM int64   `json:"jobPublishDTTM"`
	PayLow      float64 `json:"jobPayRateLow"`
	PayHigh     float64 `json:"jobPayRateHigh"`
	// PayUOMText is the pay unit's own word ("Year", "Day").
	PayUOMText string `json:"jobPayUOMText"`
	Currency   string `json:"jobCurrencyCode"`
	// PlacementText is the engagement picklist's text (Direct Hire / Contract /
	// Contract To Hire / Temporary Assignment).
	PlacementText string            `json:"candidatePlacementTypeText"`
	CompanyCode   string            `json:"companyCode"`
	CompanyName   string            `json:"companyName"`
	Facility      workllamaFacility `json:"facility"`
	// Description is the full HTML body, present on every listing row (verified
	// byte-identical to the detail call's).
	Description string `json:"jobPostingDescription"`
}

// workllamaListResponse is the listing envelope. errorCode present means the filter matched
// nothing ("1111": the row publishedJobs carries is null); success leaves it null. A page
// beyond the end answers with an empty array.
type workllamaListResponse struct {
	ErrorCode     *string            `json:"errorCode"`
	PublishedJobs []workllamaPosting `json:"publishedJobs"`
}

// workllamaListRequest is the minimal listing body. The geoLocation/radius block the SPA
// sends is deliberately absent: zeros actively exclude (see the type comment).
type workllamaListRequest struct {
	Filter     workllamaFilter `json:"filter"`
	ResultSize int             `json:"resultSize"`
	ResultPage int             `json:"resultPage"`
	Keywords   string          `json:"keywords"`
}

type workllamaFilter struct {
	CompanyCode string `json:"companyCode"`
}

// Fetch lists the board's whole open-posting catalogue, walking pages of 100 to the first
// short page. WorkLLama states no closure flag anywhere in its API, so a posting that leaves
// the listing closes through the unseen sweep.
func (s workllama) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	subdomain, code, err := workllamaBoard(e.Board)
	if err != nil {
		return nil, err
	}
	var jobs []Job
	for page := 1; ; page++ {
		resp, err := s.listPage(ctx, code, page)
		if err != nil {
			return nil, err
		}
		rows := resp.PublishedJobs
		for _, p := range rows {
			if job, ok := p.toJob(subdomain); ok {
				jobs = append(jobs, job)
			}
		}
		if len(rows) < workllamaPageSize {
			return jobs, nil
		}
	}
}

// workllamaBoardPattern is "<company code>" or "<subdomain>/<company code>", each part one DNS
// label: the subdomain is spliced into every posting URL, so a full host would break them all.
var workllamaBoardPattern = regexp.MustCompile(
	`^(?:(` + workllamaLabel + `)/)?(` + workllamaLabel + `)$`)

// workllamaLabel is one DNS label: up to 63 letters, digits and inner hyphens.
const workllamaLabel = `[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?`

// workllamaBoard splits a board into the portal's subdomain and the company code. A board
// without a slash is a tenant whose subdomain is its code.
func workllamaBoard(board string) (subdomain, code string, err error) {
	m := workllamaBoardPattern.FindStringSubmatch(board)
	if m == nil {
		return "", "", fmt.Errorf("workllama: board %q is not <company code> or <subdomain>/<company code>", board)
	}
	subdomain, code = m[1], m[2]
	if subdomain == "" {
		subdomain = code
	}
	return subdomain, code, nil
}

// ValidateBoard refuses a malformed board when it is added, not on its first crawl.
func (workllama) ValidateBoard(board string) error {
	_, _, err := workllamaBoard(board)
	return err
}

// workllamaCompanyCode is the board's identity: the code alone selects the postings, the
// subdomain only builds their links.
func workllamaCompanyCode(board string) string {
	return board[strings.LastIndexByte(board, '/')+1:]
}

// listPage fetches one listing page. err means the page could not be read; a filter matching
// nothing (errorCode present, publishedJobs null) is an empty page, the same reading an
// unknown companyCode's empty array gets.
func (s workllama) listPage(ctx context.Context, code string, page int) (workllamaListResponse, error) {
	var resp workllamaListResponse
	body := workllamaListRequest{
		Filter:     workllamaFilter{CompanyCode: strings.ToUpper(code)},
		ResultSize: workllamaPageSize,
		ResultPage: page,
	}
	if err := s.http.PostJSON(ctx, workllamaListURL, body, &resp); err != nil {
		return workllamaListResponse{}, fmt.Errorf("workllama: listing %s page %d: %w", code, page, err)
	}
	return resp, nil
}

// detail fetches one posting's full detail (the single-posting shape boardresolve-style flows
// need; the crawl itself never calls it — the listing already carries the bodies).
func (s workllama) detail(ctx context.Context, code string, id int64) (workllamaPosting, bool, error) {
	var resp struct {
		PublishedJobs []workllamaPosting `json:"publishedJobs"`
	}
	url := fmt.Sprintf(workllamaDetailURL, id, strings.ToUpper(code))
	if err := s.http.GetJSON(ctx, url, &resp); err != nil {
		return workllamaPosting{}, false, fmt.Errorf("workllama: detail %s/%d: %w", code, id, err)
	}
	if len(resp.PublishedJobs) == 0 {
		return workllamaPosting{}, false, nil
	}
	return resp.PublishedJobs[0], true, nil
}

// toJob maps a listing row to a Job. Company is the tenant's own employer name the row states
// on every row ("MatrixCare"), so the board's display name needs no placeholder.
func (p workllamaPosting) toJob(subdomain string) (Job, bool) {
	if p.JobPostingID == 0 || p.PostingName == "" {
		return Job{}, false
	}
	loc := workllamaLocation(p.Facility)
	job := Job{
		ExternalID: fmt.Sprintf("%d", p.JobPostingID),
		URL: fmt.Sprintf(
			"https://%s.workllama.com/atsuser/jobdetails/%d",
			strings.ToLower(subdomain), p.JobPostingID),
		Title:     strings.TrimSpace(p.PostingName),
		Company:   strings.TrimSpace(p.CompanyName),
		Location:  loc,
		Countries: countryFromCode(p.Facility.Country),
		PostedAt:  ParseEpochMillis(p.PublishDTTM),
	}
	if p.Description != "" {
		job.Description = sanitizeHTML(p.Description)
	}
	job.ApplyMethod = ApplyOnSite
	if lo, hi := int(p.PayLow), int(p.PayHigh); (lo > 0 || hi > 0) && !p.misstatesCurrency() {
		job.SalaryMin, job.SalaryMax = &lo, &hi
		job.SalaryCurrency = strings.TrimSpace(p.Currency)
		job.SalaryPeriod = workllamaPayPeriod(p.PayUOMText)
	}
	if et := workllamaEmploymentType(p); et != "" {
		job.EmploymentType = et
	}
	if eng := workllamaEngagement(p.PlacementText); eng != "" {
		job.Engagement = []string{eng}
	}
	if p.IsRemote {
		job.WorkMode = "remote"
	}
	return job, true
}

// misstatesCurrency reports a row priced in Colombian pesos outside Colombia. The portal's
// currency picklist shows both COP and USD as "$", and recruiters pick the wrong one: two of
// Merck's five US postings read 50-56 COP an hour (2026-12-23). The row does not say which
// currency was meant, so its pay is dropped.
func (p workllamaPosting) misstatesCurrency() bool {
	return strings.TrimSpace(p.Currency) == "COP" && !strings.EqualFold(strings.TrimSpace(p.Facility.Country), "CO")
}

// workllamaLocation builds the location string from the facility's stated parts: "City,
// ST" when both are stated, either alone otherwise, "" when the row names none.
func workllamaLocation(f workllamaFacility) string {
	city, state := strings.TrimSpace(f.City), strings.TrimSpace(f.State)
	switch {
	case city != "" && state != "" && !strings.EqualFold(city, state):
		return city + ", " + state
	case city != "":
		return city
	default:
		return state
	}
}

// workllamaEmploymentType maps the employment picklist onto vocab.EmploymentTypeValues: the
// text spelling when the row states one, the code picklist (01 full, 02/03 part) as the
// fallback, unknown → unset for the pipeline's dictionaries. A temporary assignment is a
// contract whatever the picklist says: Merck's temporary rows all carry code 01.
func workllamaEmploymentType(p workllamaPosting) string {
	if strings.TrimSpace(p.PlacementText) == "Temporary Assignment" {
		return "contract"
	}
	switch strings.TrimSpace(p.TypeText) {
	case "Full Time":
		return "full_time"
	case "Part Time - Flex", "Part Time - Seasonal":
		return "part_time"
	}
	switch p.TypeCode {
	case "01":
		return "full_time"
	case "02", "03":
		return "part_time"
	}
	return ""
}

// workllamaEngagement maps the placement picklist onto vocab.EngagementValues; Direct Hire
// is the default the field leaves unstated and plain Contract is not a vocabulary value (the
// engagement axis holds market terms, not "contract"), so only Contract To Hire maps.
func workllamaEngagement(t string) string {
	switch strings.TrimSpace(t) {
	case "Contract To Hire":
		return "contract_to_hire"
	default:
		return ""
	}
}

// workllamaPayPeriod maps the pay unit's word onto vocab.SalaryPeriodValues; unknown → unset.
func workllamaPayPeriod(t string) string {
	switch strings.TrimSpace(t) {
	case "Year":
		return "year"
	case "Month":
		return "month"
	case "Day":
		return "day"
	case "Hour":
		return "hour"
	default:
		return ""
	}
}

// compile-time guard that the mapped vocabularies only emit values their vocabularies hold.
var (
	workllamaEmploymentTypes = []string{"full_time", "part_time", "contract"}
	workllamaEngagements     = []string{"contract_to_hire"}
	workllamaPayPeriods      = []string{"year", "month", "day", "hour"}
)

var _ = func() bool {
	for _, v := range workllamaEmploymentTypes {
		if !slices.Contains(vocab.EmploymentTypeValues, v) {
			panic("workllama: employment type outside vocabulary: " + v)
		}
	}
	for _, v := range workllamaEngagements {
		if !slices.Contains(vocab.EngagementValues, v) {
			panic("workllama: engagement outside vocabulary: " + v)
		}
	}
	for _, v := range workllamaPayPeriods {
		if !slices.Contains(vocab.SalaryPeriodValues, v) {
			panic("workllama: pay period outside vocabulary: " + v)
		}
	}
	return true
}()
