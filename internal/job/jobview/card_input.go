package jobview

import (
	"strings"
	"time"
)

// This file is deliberately NOT in cmd/gen-contracts' tygo include list, unlike card.go:
// it is how a Card is built, not what a Card is, and its time.Time fields would reach
// the SPA as `any` and fail the lint gate.

// CardInput is the row a Card is projected from. Geography arrives from both sides:
// the dictionary's reading wins where it resolved a concrete place, the model's stands
// in only where it did not.
type CardInput struct {
	ApplicationDeadline *time.Time
	PublicSlug          string
	Title               string
	Company             string
	ClosedAt            *time.Time
	Location            string
	WorkMode            string
	Seniority           string
	EmploymentType      string
	DictCountries       []string
	DictRegions         []string
	LLMCountries        []string
	LLMRegions          []string
	Skills              []string
	Collections         []string
	AIInterviewReports  int32
	PostedAt            *time.Time
	CreatedAt           *time.Time
	Blurb               string
	// Description is the posting text, set only for a row whose geography the description
	// can still change (see geo_description in ListUserJobs); empty otherwise.
	Description string
}

// NewCard projects a listing row into the card wire shape, applying the same
// geography rule as the full projection. It differs only in what it does not serve: the
// card has no cities, and it reads the description only when the row carries it.
func NewCard(in CardInput) Card {
	llmCountries, llmRegions := in.LLMCountries, in.LLMRegions
	if len(llmCountries)+len(llmRegions) > 0 {
		llmCountries, llmRegions, _, _ = descriptionGeography(in.DictCountries, in.DictRegions,
			in.WorkMode, in.Location, in.Description, llmCountries, llmRegions, false)
	}
	countries, regions := geoFacet(in.DictCountries, in.DictRegions, llmCountries, llmRegions)
	return Card{
		ApplicationDeadline: dateString(in.ApplicationDeadline),
		PublicSlug:          in.PublicSlug,
		Title:               in.Title,
		Company:             in.Company,
		ClosedAt:            rfc3339Ptr(in.ClosedAt),
		Location:            strings.TrimSpace(in.Location),
		WorkMode:            in.WorkMode,
		Seniority:           in.Seniority,
		EmploymentType:      in.EmploymentType,
		Countries:           countries,
		Regions:             regions,
		Skills:              normalizeSet(in.Skills),
		Collections:         in.Collections,
		AIInterviewReports:  in.AIInterviewReports,
		PostedAt:            rfc3339Ptr(effectivePosted(in.PostedAt, in.CreatedAt, time.Now())),
		Blurb:               strings.TrimSpace(in.Blurb),
	}
}
