package jobdedup

import (
	"context"
	"fmt"
	"slices"

	"github.com/strelov1/freehire/internal/job/jobhash"
	"github.com/strelov1/freehire/internal/platform/db"
)

// fingerprintBatch bounds how many descriptions RefreshFingerprints holds in memory.
const fingerprintBatch = 500

// FingerprintStore is the slice of db.Queries RefreshFingerprints needs.
type FingerprintStore interface {
	ListRoleTexts(ctx context.Context, ids []int64) ([]db.ListRoleTextsRow, error)
	SetRoleFingerprints(ctx context.Context, arg db.SetRoleFingerprintsParams) error
}

// RefreshFingerprints rewrites role_fingerprint on postings that just moved to the company page
// slug. The page is hashed into it (jobhash.RoleFingerprint) and SQL cannot compute it, so a
// statement that changes company_slug leaves the old page's value behind, and the exact duplicate
// pass never joins the posting to its copy from the employer's other board. A crawl that only
// touches a posting it knows does not repair that: naming 313 boards on 2026-12-31 left 41,549
// postings on the site twice. Run it in the move's transaction: a later run does not list the
// moved rows, and a crawl in between would have its own value overwritten.
func RefreshFingerprints(ctx context.Context, q FingerprintStore, slug string, ids []int64) error {
	for part := range slices.Chunk(ids, fingerprintBatch) {
		rows, err := q.ListRoleTexts(ctx, part)
		if err != nil {
			return fmt.Errorf("role fingerprints of %s: read: %w", slug, err)
		}
		var set db.SetRoleFingerprintsParams
		for _, r := range rows {
			set.Ids = append(set.Ids, r.ID)
			set.Fingerprints = append(set.Fingerprints, jobhash.RoleFingerprint(db.UpsertJobParams{
				CompanySlug: slug, Title: r.Title, Description: r.Description,
			}))
		}
		if err := q.SetRoleFingerprints(ctx, set); err != nil {
			return fmt.Errorf("role fingerprints of %s: write: %w", slug, err)
		}
	}
	return nil
}
