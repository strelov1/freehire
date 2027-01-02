package certifications

import (
	"context"
	"slices"

	"github.com/strelov1/freehire/internal/dict/skilltag"
)

// curated is the list kept in this repository: programmes with no machine-readable catalog.
// Add one only while it can still be earned and its url is the issuer's own page; Microsoft's
// come from the Microsoft Learn catalog and are not repeated here. A programme removed from
// the list is closed three days later (see Run).
type curated struct{}

// Curated builds the adapter over the repository's own list.
func Curated() Source { return curated{} }

func (curated) Provider() string { return "curated" }

func (curated) Fetch(context.Context) ([]Certification, error) {
	var out []Certification
	for _, issuer := range slices.Concat(curatedCloud, curatedTechnology, curatedProfessional) {
		for _, p := range issuer.programmes {
			out = append(out, Certification{
				ExternalID: p.slug,
				Slug:       p.slug,
				Name:       p.name,
				Issuer:     issuer.name,
				Category:   p.category,
				Level:      p.level,
				URL:        p.url,
				Summary:    p.summary,
				Skills:     skilltag.Canonicalize(p.skills),
			})
		}
	}
	return out, nil
}

type programme struct {
	slug, name, category, level, url, summary string
	skills                                    []string
}

type issuerProgrammes struct {
	name       string
	programmes []programme
}
