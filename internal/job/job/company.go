package job

import (
	"context"
	"fmt"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/platform/db"
)

// CompanyAliases reads the merge registry (company_slug_aliases). *db.Queries is one.
type CompanyAliases interface {
	ResolveCompanySlugAliases(ctx context.Context, foldedKeys []string) ([]db.ResolveCompanySlugAliasesRow, error)
}

// ResolveCompany files a posting that is about to be written under the employer its company was
// merged into. Without it one posting under the retired spelling opens the retired company page
// again. The crawl resolves a whole board in one read (internal/ingest/pipeline); a writer of single
// postings calls this before it maps the fields to params, whose fingerprints read the slug.
//
// As in the crawl, the name changes only for a moderator's alias, and only when the canon's name
// derives back to the canon's slug. The public slug follows the name.
func (f *Fields) ResolveCompany(ctx context.Context, aliases CompanyAliases) error {
	if f.CompanySlug == "" {
		return nil
	}
	rows, err := aliases.ResolveCompanySlugAliases(ctx, []string{normalize.FoldSlug(f.CompanySlug)})
	if err != nil {
		return fmt.Errorf("resolve company %s: %w", f.CompanySlug, err)
	}
	if len(rows) == 0 {
		return nil
	}
	f.CompanySlug = rows[0].CanonicalSlug
	if name := rows[0].DisplayName; name != "" && normalize.CompanySlug(name) == f.CompanySlug {
		f.Company = name
		f.PublicSlug = normalize.JobSlug(f.Title, name, f.Source, f.ExternalID)
	}
	return nil
}
