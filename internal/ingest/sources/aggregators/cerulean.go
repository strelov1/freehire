package aggregators

import (
	"context"
	"fmt"
	"html"
	"log"
	"net/url"
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/job/outboundurl"
)

const (
	ceruleanSearchURL = "https://ceruleanjobs.com/api/search"
	ceruleanPageSize  = 48 // Maximum accepted by the Search API.
	ceruleanMaxPages  = 5  // Bound each keyword board to 240 search results per crawl.
)

type cerulean struct{ http kit.JSONGetter }

// NewCerulean searches the public luxury jobs API. Board is a keyword and Region is an optional location.
func NewCerulean(c kit.JSONGetter) kit.Source { return cerulean{http: c} }

func (cerulean) Provider() string { return "cerulean" }
func (cerulean) Aggregator()      {}

// A bounded keyword search cannot tell whether a missing posting closed. The liveness
// worker independently reads the status on the posting’s detail endpoint.
func (cerulean) ProbeClosing()   {}
func (cerulean) LivenessProbed() {}

type ceruleanPosting struct {
	Slug  string `json:"slug"`
	URL   string `json:"url"`
	Title string `json:"title"`
	Brand struct {
		Name string `json:"name"`
	} `json:"brand"`
	City        string `json:"city"`
	Region      string `json:"region"`
	Country     string `json:"country"`
	Description string `json:"description"`
	Summary     string `json:"summary"`
	DatePosted  string `json:"datePosted"`
}

func (s cerulean) Fetch(ctx context.Context, e kit.CompanyEntry) ([]kit.Job, error) {
	keyword := strings.TrimSpace(e.Board)
	if keyword == "" {
		return nil, fmt.Errorf("cerulean: missing search keyword")
	}
	params := url.Values{"query": {keyword}, "limit": {strconv.Itoa(ceruleanPageSize)}}
	if place := strings.TrimSpace(e.Region); place != "" {
		params.Set("location", place)
	}
	var jobs []kit.Job
	seen := make(map[string]bool)
	// The pipeline discards every job returned alongside an error. A later page's failure
	// keeps what earlier pages read: no unseen sweep acts on this listing (ProbeClosing).
	stop := func(err error) ([]kit.Job, error) {
		if len(jobs) > 0 {
			log.Printf("cerulean: keeping %d postings after partial search %q: %v", len(jobs), keyword, err)
			return jobs, nil
		}
		return nil, err
	}
	for page, offset := 0, 0; page < ceruleanMaxPages; page++ {
		params.Set("offset", strconv.Itoa(offset))
		var data struct {
			Results []ceruleanPosting `json:"results"`
			HasMore *bool             `json:"hasMore"`
		}
		if err := s.http.GetJSON(ctx, ceruleanSearchURL+"?"+params.Encode(), &data); err != nil {
			return stop(fmt.Errorf("cerulean: search at offset %d: %w", offset, err))
		}
		if data.Results == nil || data.HasMore == nil || (*data.HasMore && len(data.Results) == 0) {
			return stop(fmt.Errorf("cerulean: incomplete search page at offset %d", offset))
		}
		for _, row := range data.Results {
			id := outboundurl.CeruleanSlug(row.URL)
			title, employer := strings.TrimSpace(row.Title), strings.TrimSpace(row.Brand.Name)
			if id == "" || id != row.Slug || seen[id] || title == "" || employer == "" {
				continue
			}
			seen[id] = true
			description := row.Description
			if description == "" {
				description = row.Summary
			}
			jobs = append(jobs, kit.Job{
				ExternalID: id, URL: row.URL, Title: title, Company: employer,
				Location:    kit.DistinctJoin([]string{row.City, row.Region, row.Country}, ", ", strings.TrimSpace),
				Countries:   kit.CountryFromCode(row.Country),
				Description: html.EscapeString(description), // Search returns plain-text excerpts.
				PostedAt:    kit.ParseRFC3339(row.DatePosted),
			})
		}
		offset += len(data.Results)
		if !*data.HasMore {
			break
		}
	}
	return jobs, nil
}
