package sources

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// sourceflow adapts recruitment-agency websites built on SourceFlow (sourceflow.co.uk), a UK
// website platform for staffing firms (Koda Staff, Xcede, Vetro, Hero, Maxwell Bond…). The
// board is the agency site's HOST (www.kodastaff.com): every SourceFlow site serves the same
// keyless job-search endpoint its own JobsFeed component calls,
//
//	POST https://<host>/_sf/api/v1/jobs/search.json
//	    {"job_search":{"query":"","location":{},"filters":{},"commute_filter":{},
//	                   "offset":0,"jobs_per_page":50}}
//
// which answers {total_size, results:[{job:{…}}]} with the FULL HTML description on every row,
// so one paged sweep is the whole catalogue and there is no detail fetch. The page is capped at
// 50 rows whatever jobs_per_page asks; offset walks it (verified live 2026-12-08 on
// vetrorecruitment.co.uk, 909 postings). A posting's page is /jobs/<url_slug> on every site
// checked (kodastaff, xcede, vetro, hero, maxwellbond); /job/<slug> is a 404.
//
// The postings are the agency's own vacancies for clients it does not name, so Company is the
// board's (the agency's), as bullhorn's agency boards do.
type sourceflow struct {
	http JSONPoster
}

// NewSourceflow builds the SourceFlow adapter over the given HTTP client.
func NewSourceflow(c JSONPoster) Source { return sourceflow{http: c} }

func (sourceflow) Provider() string { return "sourceflow" }

// FullBoardListing: Fetch walks offset pages until it has read total_size postings, and fails
// rather than returning a partial list when a page comes back short of that.
func (sourceflow) FullBoardListing() {}

// EmptyBoardListing: an empty result is returned only for an answer that carries the results
// array with total_size 0; an answer without the array fails Fetch (errListingAbsent).
func (sourceflow) EmptyBoardListing() {}

const (
	sourceflowPageSize = 50
	// sourceflowMaxPages bounds the walk (50,000 postings), far above the largest site seen.
	sourceflowMaxPages = 1000
)

// ValidateBoard accepts only a bare host: the board is spliced into the request URL, so a
// scheme, path, port or userinfo would address something other than the agency's site.
func (sourceflow) ValidateBoard(board string) error {
	u, err := url.Parse("https://" + board)
	if err != nil || board == "" || u.Host != board || u.Hostname() != board || !strings.Contains(board, ".") {
		return fmt.Errorf("sourceflow: board %q is not a bare host", board)
	}
	return nil
}

type sourceflowRequest struct {
	JobSearch sourceflowSearch `json:"job_search"`
}

type sourceflowSearch struct {
	Query         string         `json:"query"`
	Location      map[string]any `json:"location"`
	Filters       map[string]any `json:"filters"`
	CommuteFilter map[string]any `json:"commute_filter"`
	Offset        int            `json:"offset"`
	JobsPerPage   int            `json:"jobs_per_page"`
}

type sourceflowResponse struct {
	// TotalSize and Results are pointers so an answer without them reads as absent, not as an
	// empty board.
	TotalSize *int `json:"total_size"`
	Results   *[]struct {
		Job sourceflowJob `json:"job"`
	} `json:"results"`
}

type sourceflowJob struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	Addresses        []string `json:"addresses"`
	OriginalLocation string   `json:"original_location"`
	URLSlug          string   `json:"url_slug"`
	// PublishedAt is epoch seconds.
	PublishedAt int64 `json:"published_at"`
	DerivedInfo struct {
		Locations []struct {
			PostalAddress struct {
				RegionCode string `json:"region_code"`
			} `json:"postal_address"`
		} `json:"locations"`
	} `json:"derived_info"`
	// Categories are the site's own facets (Employment Type, Work Arrangement, Sectors…);
	// their names are per-site, so only the two spellings below are read.
	Categories []struct {
		Name   string `json:"name"`
		Values []struct {
			Name string `json:"name"`
		} `json:"values"`
	} `json:"categories"`
}

func (s sourceflow) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	if err := s.ValidateBoard(e.Board); err != nil {
		return nil, err
	}
	endpoint := "https://" + e.Board + "/_sf/api/v1/jobs/search.json"

	var jobs []Job
	seen := map[string]bool{}
	read := 0
	for page := 0; page < sourceflowMaxPages; page++ {
		body := sourceflowRequest{JobSearch: sourceflowSearch{
			Location: map[string]any{}, Filters: map[string]any{}, CommuteFilter: map[string]any{},
			Offset: read, JobsPerPage: sourceflowPageSize,
		}}
		var resp sourceflowResponse
		if err := s.http.PostJSON(ctx, endpoint, body, &resp); err != nil {
			return nil, fmt.Errorf("sourceflow: listing %s offset %d: %w", e.Board, read, err)
		}
		if resp.Results == nil {
			return nil, errListingAbsent("sourceflow", e.Board, "results")
		}
		if resp.TotalSize == nil || *resp.TotalSize < 0 {
			return nil, errListingAbsent("sourceflow", e.Board, "total_size")
		}
		total := *resp.TotalSize
		rows := *resp.Results
		for _, r := range rows {
			if r.Job.ID == "" || seen[r.Job.ID] {
				continue
			}
			seen[r.Job.ID] = true
			jobs = append(jobs, r.Job.toJob(e))
		}
		// read advances the offset by raw rows; completeness is judged on distinct ids, since a
		// repeated or id-less row says nothing about the posting it displaced.
		read += len(rows)
		if read >= total {
			if len(seen) < total {
				return nil, fmt.Errorf("sourceflow: listing %s read %d distinct of %d postings", e.Board, len(seen), total)
			}
			return jobs, nil
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("sourceflow: listing %s ended at %d of %d postings", e.Board, read, total)
		}
	}
	return nil, fmt.Errorf("sourceflow: listing %s exceeded %d pages", e.Board, sourceflowMaxPages)
}

// toJob maps a listed row with an id. A row missing its title or slug is still a posting the
// listing named, so it is yielded Unreadable (the pipeline withholds the board's close) rather
// than dropped, which would let the sweep close it.
func (j sourceflowJob) toJob(e CompanyEntry) Job {
	if strings.TrimSpace(j.Title) == "" || j.URLSlug == "" {
		return Job{ExternalID: j.ID, Company: e.Company, Unreadable: true}
	}
	job := Job{
		ExternalID:  j.ID,
		URL:         "https://" + e.Board + "/jobs/" + url.PathEscape(j.URLSlug),
		Title:       strings.TrimSpace(j.Title),
		Company:     e.Company,
		Location:    firstNonEmpty(strings.TrimSpace(j.OriginalLocation), strings.Join(j.Addresses, "; ")),
		Description: sanitizeHTML(j.Description),
		PostedAt:    parseEpochSeconds(j.PublishedAt),
		ApplyMethod: ApplyOnSite,
	}
	if len(j.DerivedInfo.Locations) > 0 {
		job.Countries = countryFromCode(j.DerivedInfo.Locations[0].PostalAddress.RegionCode)
	}
	for _, c := range j.Categories {
		for _, v := range c.Values {
			switch strings.ToLower(strings.TrimSpace(c.Name)) {
			case "work arrangement", "work type", "workplace":
				if m := workplaceTypeMode(v.Name); m != "" && job.WorkMode == "" {
					job.WorkMode = m
					job.Remote = m == "remote"
				}
			case "employment type", "job type", "contract type":
				if t := sourceflowEmploymentType(v.Name); t != "" && job.EmploymentType == "" {
					job.EmploymentType = t
				}
			}
		}
	}
	return job
}

// sourceflowEmploymentType maps the agency's own employment-type label onto
// vocab.EmploymentTypeValues. "Permanent" states tenure, not hours, so it maps to nothing.
func sourceflowEmploymentType(label string) string {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "contract", "temporary", "temp", "interim", "freelance", "fixed term", "fixed-term":
		return "contract"
	case "part time", "part-time":
		return "part_time"
	case "full time", "full-time":
		return "full_time"
	default:
		return ""
	}
}
