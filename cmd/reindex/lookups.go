package main

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
)

// withLocal runs read in a transaction under one SET LOCAL setting.
func withLocal[T any](ctx context.Context, pool *pgxpool.Pool, setting string, read func(context.Context, *db.Queries) (T, error)) (T, error) {
	var result T
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL "+setting); err != nil {
			return err
		}
		var err error
		result, err = read(ctx, db.New(tx))
		return err
	})
	return result, err
}

// buildRealityLookup precomputes the whole-catalogue role-cluster counts once, so classification is a map read.
func buildRealityLookup(ctx context.Context, q *db.Queries) (realityLookup, error) {
	rows, err := q.RoleClusterCountsAll(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string][2]int, len(rows))
	for _, r := range rows {
		m[r.CompanySlug+"\x00"+r.RoleFingerprint.String] = [2]int{int(r.RepostCount), int(r.MassCount)}
	}
	return func(cs, fp string) (int, int) {
		if v, ok := m[cs+"\x00"+fp]; ok {
			return v[0], v[1]
		}
		return 1, 1
	}, nil
}

// buildClosureGeoLookup precomputes the whole-catalogue duplicate-closure geography union once
// (DuplicateClosureGeoAll returns only rows representing at least one other open row). A row representing
// nobody is absent and resolves to a zero ClosureGeo, a no-op widening.
func buildClosureGeoLookup(ctx context.Context, q *db.Queries) (closureGeoLookup, error) {
	rows, err := q.DuplicateClosureGeoAll(ctx, sources.TaxonomyAggregatorProviders())
	if err != nil {
		return nil, err
	}
	m := make(map[int64]jobview.ClosureGeo, len(rows))
	for _, r := range rows {
		m[r.OwnerID] = jobview.ClosureGeo{Countries: r.Countries, Regions: r.Regions, Cities: r.Cities, Metros: r.Metros}
	}
	return func(ownerID int64) jobview.ClosureGeo { return m[ownerID] }, nil
}

// sourceTypeOf is each source's `source_type` document attribute, resolved once from the
// adapter taxonomy (which needs no credential, so every host answers alike).
var sourceTypeOf = sources.SourceTypes(sources.Taxonomy())

// unseenWindows is how long each crawled source's postings may go unseen before they leave
// the index (search.Withheld), resolved once from the same adapter taxonomy.
var unseenWindows = search.UnseenWindows(sources.UnseenWindows(sources.Taxonomy(), search.UnseenWindow))
