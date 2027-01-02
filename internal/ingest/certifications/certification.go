// Package certifications gathers professional certifications into the certifications
// table: a list kept in this repository and the Microsoft Learn catalog. Like events, it is
// a sibling of the job crawl, not part of it. Each source is one adapter returning
// []Certification; Run upserts them, closes what a source stopped listing and counts the
// open postings that name each one.
package certifications

import (
	"context"
	"errors"
)

// Category is the area a certification belongs to; the values match
// certifications_category_check.
const (
	CategoryCloud             = "cloud"
	CategorySecurity          = "security"
	CategoryDevOps            = "devops"
	CategoryData              = "data"
	CategoryNetworking        = "networking"
	CategoryProjectManagement = "project_management"
	CategoryAgile             = "agile"
	CategoryFinance           = "finance"
	CategorySafety            = "safety"
	CategoryOther             = "other"
)

// Level is how advanced the programme is; "" when it has no level of its own. The values
// match certifications_level_check.
const (
	LevelFoundational = "foundational"
	LevelAssociate    = "associate"
	LevelProfessional = "professional"
	LevelExpert       = "expert"
)

// Categories and Levels are the closed vocabularies, for callers that validate a filter.
var (
	Categories = []string{
		CategoryCloud, CategorySecurity, CategoryDevOps, CategoryData, CategoryNetworking,
		CategoryProjectManagement, CategoryAgile, CategoryFinance, CategorySafety, CategoryOther,
	}
	Levels = []string{LevelFoundational, LevelAssociate, LevelProfessional, LevelExpert}
)

// Certification is one programme as a source describes it.
type Certification struct {
	ExternalID string
	// Slug is internal/dict/certification's canonical where the dictionary knows the
	// programme.
	Slug     string
	Name     string
	Issuer   string
	Category string
	Level    string
	URL      string
	Summary  string
	Skills   []string
}

// ErrPartial marks a fetch that read only part of its source: what it returned is written,
// and nothing of the source is closed.
var ErrPartial = errors.New("certifications: source read only in part")

// Source is one list of certifications.
type Source interface {
	Provider() string
	Fetch(ctx context.Context) ([]Certification, error)
}

// Client is what the adapters need from the HTTP client; *sources.Client satisfies it.
type Client interface {
	GetJSON(ctx context.Context, url string, v any) error
	GetText(ctx context.Context, url string) (string, error)
}

// All builds every adapter over one client.
func All(c Client) []Source {
	return []Source{
		Curated(),
		NewMicrosoftLearn(c),
	}
}
