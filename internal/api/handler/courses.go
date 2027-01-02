package handler

import (
	"context"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/ingest/courses"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
)

// coursesHandlers serves the public course reads (the courses table cmd/ingest-courses
// crawls). Every read is Postgres; there is no search index.
type coursesHandlers struct {
	queries *db.Queries
}

func (h *coursesHandlers) register(api fiber.Router, contract fiber.Handler) {
	// The sitemap literal precedes the :slug route so it is not read as a slug.
	api.Get("/courses/sitemap", contract)
	api.Get("/courses", contract)
	api.Get("/courses/:slug", contract)
}

// courseSitemapChunk is one sitemap file's worth of pages, under the protocol's 50,000.
// The web's COURSE_SITEMAP_CHUNK must equal it.
const courseSitemapChunk = 40000

// maxCourseQuery bounds how much of q is read: the search's cost grows with its words, and
// the route is public.
const maxCourseQuery = 200

// courseListParams is every query param ListCourses reads; anything else is reported in
// meta.ignored_params.
var courseListParams = []string{"q", "provider", "source", "language", "level", "skill", "certification", "limit", "offset"}

var (
	courseSources = courses.Providers()
	courseLevels  = []string{courses.LevelBeginner, courses.LevelIntermediate, courses.LevelAdvanced}
)

func (h *coursesHandlers) ListCourses(ctx context.Context, params apigen.ListCoursesParams) (*apigen.ListCoursesOK, error) {
	limit, offset, err := contractPageWindowed(ctx, defaultLimit, maxLimit)
	if err != nil {
		return nil, err
	}
	vals := contractQuery(ctx)
	ignoredValues := map[string][]string{}
	// Codes and slugs are stored lowercase; an address may spell them otherwise.
	lowered := func(name string) []string {
		values := facetValues(vals, name)
		for i, v := range values {
			values[i] = strings.ToLower(v)
		}
		return values
	}
	typed := courses.BoundQuery(params.Q.Or(""), maxCourseQuery)
	// Not facetValues: an organisation's name may hold a comma of its own.
	providers := slices.DeleteFunc(append([]string{}, vals["provider"]...), func(v string) bool { return v == "" })
	filter := db.ListCoursesParams{
		Providers:      providers,
		Sources:        closedFacet(vals, "source", courseSources, ignoredValues),
		Languages:      lowered("language"),
		Levels:         closedFacet(vals, "level", courseLevels, ignoredValues),
		Skills:         lowered("skill"),
		Certifications: lowered("certification"),
		Q:              courses.SearchText(typed),
		Typed:          typed,
		Lim:            int32(limit),  //nolint:gosec // bounded by maxLimit
		Off:            int32(offset), //nolint:gosec // bounded by maxPageWindow
	}
	rows, err := h.queries.ListCourses(ctx, filter)
	if err != nil {
		return nil, err
	}
	total, err := h.queries.CountCourses(ctx, db.CountCoursesParams{
		Providers: filter.Providers, Sources: filter.Sources, Languages: filter.Languages, Levels: filter.Levels,
		Skills: filter.Skills, Certifications: filter.Certifications, Q: filter.Q,
	})
	if err != nil {
		return nil, err
	}
	items := make([]apigen.Course, len(rows))
	for i, r := range rows {
		items[i] = course(db.GetCourseBySlugRow(r))
	}
	return &apigen.ListCoursesOK{Data: items, Meta: apigen.ListMeta{
		Total: total, Limit: int64(limit), Offset: int64(offset),
		IgnoredParams: contractIgnoredParams(search.UnknownParamsAgainst(vals, courseListParams)),
		IgnoredValues: contractIgnoredValues(ignoredValues),
	}}, nil
}

func (h *coursesHandlers) GetCourse(ctx context.Context, params apigen.GetCourseParams) (*apigen.GetCourseOK, error) {
	row, err := h.queries.GetCourseBySlug(ctx, params.Slug)
	if err != nil { // an unknown slug is ErrNoRows, which the shared mapper answers 404
		return nil, err
	}
	return &apigen.GetCourseOK{Data: course(row)}, nil
}

func (h *coursesHandlers) CourseSitemap(ctx context.Context, _ apigen.CourseSitemapParams) (*apigen.CourseSitemapOK, error) {
	_, offset, err := contractPageBounded(ctx, defaultLimit, maxLimit)
	if err != nil {
		return nil, err
	}
	rows, err := h.queries.ListCoursesForSitemap(ctx, db.ListCoursesForSitemapParams{
		Lim: courseSitemapChunk,
		Off: int32(offset), //nolint:gosec // bounded by contractPage
	})
	if err != nil {
		return nil, err
	}
	out := make([]apigen.CourseSitemapEntry, len(rows))
	for i, r := range rows {
		out[i] = apigen.CourseSitemapEntry{Slug: r.Slug, Lastmod: r.FirstSeenAt.Time.UTC()}
	}
	return &apigen.CourseSitemapOK{Data: out}, nil
}

// course is the wire shape of one course row.
func course(c db.GetCourseBySlugRow) apigen.Course {
	return apigen.Course{
		Slug:           c.Slug,
		Source:         c.Source,
		Title:          c.Title,
		URL:            c.URL,
		Provider:       optString(c.Provider),
		Summary:        optString(c.Summary),
		Level:          optString(c.Level),
		Language:       optString(c.Language),
		DurationHours:  nilFloat8(c.DurationHours),
		IsFree:         nilPgBool(c.IsFree),
		ImageURL:       optString(c.ImageUrl),
		Skills:         c.Skills,
		Certifications: c.Certifications,
		ClosedAt:       nilTimestamptz(c.ClosedAt),
	}
}
