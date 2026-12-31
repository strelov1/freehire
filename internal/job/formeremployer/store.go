package formeremployer

import (
	"context"
	"fmt"
	"slices"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/platform/db"
)

// Store answers the filter for one signed-in person.
type Store struct {
	q *db.Queries
}

// NewStore wraps the queries the lookup reads.
func NewStore(q *db.Queries) *Store { return &Store{q: q} }

// Slugs returns the hiring companies the user has worked at and left, resolved by Resolve's
// rules. An empty answer is real (nothing banked, or nothing resolves): the caller must
// narrow to nothing rather than drop the filter.
func (s *Store) Slugs(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.q.ListPastEmployerNames(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("former employers: bank: %w", err)
	}
	emps := make([]Employment, len(rows))
	for i, r := range rows {
		emps[i] = Employment{Company: r.Company, Location: r.Location}
	}
	keys := Keys(emps)
	if len(keys) == 0 {
		return nil, nil
	}

	aliasRows, err := s.q.ResolveCompanySlugAliases(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("former employers: aliases: %w", err)
	}
	canons := make(map[string][]string, len(aliasRows))
	var canonSlugs []string
	for _, r := range aliasRows {
		if slices.Contains(canons[r.Slug], r.CanonicalSlug) {
			continue
		}
		canons[r.Slug] = append(canons[r.Slug], r.CanonicalSlug)
		canonSlugs = append(canonSlugs, r.CanonicalSlug)
	}

	folds := make([]string, len(keys))
	for i, k := range keys {
		folds[i] = normalize.FoldSlug(k)
	}
	companyRows, err := s.q.ListHiringCompaniesByFoldedSlug(ctx, db.ListHiringCompaniesByFoldedSlugParams{
		FoldedKeys: folds,
		Slugs:      canonSlugs,
	})
	if err != nil {
		return nil, fmt.Errorf("former employers: companies: %w", err)
	}
	companies := make([]Company, len(companyRows))
	for i, r := range companyRows {
		companies[i] = Company{Slug: r.Slug, Countries: r.Countries}
	}
	return Resolve(emps, canons, companies), nil
}
