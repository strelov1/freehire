package handler

import (
	"context"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/ingest/certifications"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
)

// certHandlers serves the public certification reads that
// cmd/ingest-certifications fills. The table is small, so every read is Postgres; there is
// no search index.
type certHandlers struct {
	queries *db.Queries
}

func (h *certHandlers) register(api fiber.Router, contract fiber.Handler) {
	// The sitemap literal precedes the :slug route so it is not read as a slug.
	api.Get("/certifications/sitemap", contract)
	api.Get("/certifications", contract)
	api.Get("/certifications/:slug", contract)
}

// certificationListParams is every query param ListCertifications reads; anything else is
// reported in meta.ignored_params.
var certificationListParams = []string{"q", "issuer", "category", "level", "sort", "limit", "offset"}

func (h *certHandlers) ListCertifications(ctx context.Context, params apigen.ListCertificationsParams) (*apigen.CertificationList, error) {
	limit, offset, err := contractPageWindowed(ctx, defaultLimit, maxLimit)
	if err != nil {
		return nil, err
	}
	vals := contractQuery(ctx)
	ignoredValues := map[string][]string{}
	issuers := facetValues(vals, "issuer")
	for i, v := range issuers {
		issuers[i] = strings.ToLower(v)
	}
	filter := db.ListCertificationsParams{
		Issuers:    issuers,
		Categories: closedFacet(vals, "category", certifications.Categories, ignoredValues),
		Levels:     closedFacet(vals, "level", certifications.Levels, ignoredValues),
		Q:          strings.TrimSpace(params.Q.Or("")),
		Sort:       params.Sort.Or(""),
		Lim:        int32(limit),  //nolint:gosec // bounded by maxLimit
		Off:        int32(offset), //nolint:gosec // bounded by maxPageWindow
	}
	rows, err := h.queries.ListCertifications(ctx, filter)
	if err != nil {
		return nil, err
	}
	total, err := h.queries.CountCertifications(ctx, db.CountCertificationsParams{
		Issuers: filter.Issuers, Categories: filter.Categories, Levels: filter.Levels, Q: filter.Q,
	})
	if err != nil {
		return nil, err
	}
	issuerRows, err := h.queries.ListCertificationIssuers(ctx)
	if err != nil {
		return nil, err
	}
	out := &apigen.CertificationList{
		Data:    make([]apigen.Certification, len(rows)),
		Issuers: make([]apigen.CertificationIssuer, len(issuerRows)),
		Meta: apigen.ListMeta{
			Total: total, Limit: int64(limit), Offset: int64(offset),
			IgnoredParams: contractIgnoredParams(search.UnknownParamsAgainst(vals, certificationListParams)),
			IgnoredValues: contractIgnoredValues(ignoredValues),
		},
	}
	for i, r := range rows {
		out.Data[i] = certification(r)
	}
	for i, r := range issuerRows {
		out.Issuers[i] = apigen.CertificationIssuer{Name: r.Issuer, Certifications: r.Certifications}
	}
	return out, nil
}

func (h *certHandlers) GetCertification(ctx context.Context, params apigen.GetCertificationParams) (*apigen.GetCertificationOK, error) {
	row, err := h.queries.GetCertificationBySlug(ctx, params.Slug)
	if err != nil { // an unknown slug is ErrNoRows, which the shared mapper answers 404
		return nil, err
	}
	return &apigen.GetCertificationOK{Data: certification(row)}, nil
}

func (h *certHandlers) CertificationSitemap(ctx context.Context) (*apigen.CertificationSitemapOK, error) {
	rows, err := h.queries.ListCertificationsForSitemap(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.CertificationSitemapEntry, len(rows))
	for i, r := range rows {
		out[i] = apigen.CertificationSitemapEntry{Slug: r.Slug, Lastmod: r.LastSeenAt.Time.UTC()}
	}
	return &apigen.CertificationSitemapOK{Data: out}, nil
}

// certification is the wire shape of one row. Bookkeeping (ids, the source) stays out.
func certification(c db.Certification) apigen.Certification {
	return apigen.Certification{
		Slug:         c.Slug,
		Name:         c.Name,
		Issuer:       c.Issuer,
		Category:     c.Category,
		Level:        optString(c.Level),
		URL:          c.URL,
		Summary:      optString(c.Summary),
		Skills:       c.Skills,
		SearchPhrase: optString(c.SearchPhrase),
		JobCount:     nilInt8(c.JobCount),
		JobCountAt:   nilTimestamptz(c.JobCountAt),
		ClosedAt:     nilTimestamptz(c.ClosedAt),
	}
}
