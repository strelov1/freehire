package main

import (
	"context"
	"fmt"

	"github.com/strelov1/freehire/internal/ingest/pipeline"
	"github.com/strelov1/freehire/internal/platform/db"
)

// companyBlocklist is ingest_company_blocklist held in memory. A nil list blocks nothing.
type companyBlocklist struct {
	all       map[string]bool    // slug blocked on every source
	perSource map[[2]string]bool // {slug, source} blocked on one source
}

func newCompanyBlocklist(rows []db.ListIngestCompanyBlocklistRow) *companyBlocklist {
	b := &companyBlocklist{all: map[string]bool{}, perSource: map[[2]string]bool{}}
	for _, r := range rows {
		if !r.Source.Valid {
			b.all[r.CompanySlug] = true
		} else {
			b.perSource[[2]string{r.CompanySlug, r.Source.String}] = true
		}
	}
	return b
}

func loadCompanyBlocklist(ctx context.Context, q *db.Queries) (*companyBlocklist, error) {
	rows, err := q.ListIngestCompanyBlocklist(ctx)
	if err != nil {
		return nil, fmt.Errorf("load ingest company blocklist: %w", err)
	}
	return newCompanyBlocklist(rows), nil
}

func (b *companyBlocklist) blocks(slug, source string) bool {
	return b != nil && (b.all[slug] || b.perSource[[2]string{slug, source}])
}

var _ pipeline.CompanyBlocker = (*dbStore)(nil)

func (s *dbStore) BlocksCompany(source, companySlug string) bool {
	return s.blocked.blocks(companySlug, source)
}
