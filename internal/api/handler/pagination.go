package handler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"github.com/strelov1/freehire/internal/search/search"
)

// pageParamsBounded reads and clamps the shared limit/offset query params, with
// caller-supplied bounds. It refuses nothing: an absent, unreadable or out-of-range value
// still collapses to a page. Only the routes no API client is documented to call read it
// this way (the sitemap pages, which a crawler holding a stale index must never see fail,
// and the match feed); every documented list reads its limit through pageLimit, by
// pageParamsWindowed or the contract readers below.
//
// The clamp to MaxInt32 matters: paginated columns bind as Postgres int4, QueryInt accepts a
// 64-bit value, and the int32 conversion wraps NEGATIVE, which Postgres rejects, so
// ?offset=3000000000 would be a 500 rather than an empty page. This file is the ONLY place
// the offset param is read, and a test enforces that.
func pageParamsBounded(c *fiber.Ctx, fallback, ceiling int) (limit, offset int) {
	return min(max(c.QueryInt("limit", fallback), 1), ceiling), pageOffset(c.QueryInt("offset", 0))
}

// pageLimit reads the limit of a documented list: absent or empty is fallback, a whole
// number above ceiling is ceiling, and anything that is not a whole number of at least 1 is
// a 400. Above the ceiling there is a nearest page size to serve; below 1, or unreadable,
// there is none, and serving the default instead would answer 200 with a page the caller
// did not ask for.
func pageLimit(raw string, fallback, ceiling int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	// Parsed at 32 bits because the page size binds as Postgres int4. Its error is not needed:
	// wholeNumber rejects every syntax error (ParseInt reports "4294967296x" as out of range,
	// not as bad syntax), and a value past int4 comes back as MaxInt32, above the ceiling.
	n, _ := strconv.ParseInt(raw, 10, 32)
	if !wholeNumber.MatchString(raw) || n < 1 {
		return 0, fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf("invalid limit %q (want a whole number from 1 to %d)", raw, ceiling))
	}
	return min(int(n), ceiling), nil
}

// wholeNumber is the limit syntax pageLimit accepts: decimal digits, with the optional plus
// sign strconv allows.
var wholeNumber = regexp.MustCompile(`^\+?[0-9]+$`)

// pageOffset clamps an offset into Postgres int4 (see pageParamsBounded).
func pageOffset(offset int) int {
	return min(max(offset, 0), math.MaxInt32)
}

// contractPageBounded reads a contract operation's page params. The contract declares them
// as strings, so the generated server passes any value through and this decides: the limit
// by pageLimit, and an offset that does not read is 0.
func contractPageBounded(ctx context.Context, fallback, ceiling int) (limit, offset int, err error) {
	query := contractQuery(ctx)
	if limit, err = pageLimit(query.Get("limit"), fallback, ceiling); err != nil {
		return 0, 0, err
	}
	return limit, pageOffset(queryIntOr(query, "offset", 0)), nil
}

// contractPageWindowed is pageParamsWithin at the shared window for a contract operation.
func contractPageWindowed(ctx context.Context, fallback, ceiling int) (limit, offset int, err error) {
	if limit, offset, err = contractPageBounded(ctx, fallback, ceiling); err != nil {
		return 0, 0, err
	}
	return withinWindow(limit, offset, maxPageWindow)
}

// queryIntOr is Fiber's QueryInt over a parsed query: the first value, or fallback when it
// is absent or not an integer.
//
// It is parsed at 32 bits, not by Atoi, so a value past int4 comes back already clamped to
// MaxInt32 (ParseInt's ErrRange result) instead of as a 64-bit number that a later int32
// conversion would wrap negative. That is the same value pageOffset clamps to.
func queryIntOr(query url.Values, key string, fallback int) int {
	n, err := strconv.ParseInt(query.Get(key), 10, 32)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return fallback
	}
	return int(n)
}

// pageParamsWindowed reads a documented list's page params, the limit by pageLimit, and
// answers 400 rather than serving a page whose offset reaches past maxPageWindow.
//
// The clamp bounds the VALUE, not the WORK: `LIMIT n OFFSET k` reads and discards k rows, so
// a caller-chosen offset sets how much of `jobs` one request walks (minutes of disk on
// millions of rows). Deep-offset walkers exhaust the pool (defaultMaxConns = 10) and starve
// every other endpoint. Request frequency does not bound per-request cost (see
// public_read_limit.go, whose budgets split by cost, not by path).
//
// Refusing rather than clamping is deliberate: a clamped page answers 200 with rows nobody
// asked for, so a walker would loop on the same page and a person would see the wrong slice.
// One constant decides for both the Meili and Postgres lists.
func pageParamsWindowed(c *fiber.Ctx, fallback, ceiling int) (limit, offset int, err error) {
	return pageParamsWithin(c, fallback, ceiling, maxPageWindow)
}

// pageParamsWithin is pageParamsWindowed with the window named by the caller, for an
// endpoint whose rows cost more per skipped offset than the shared window allows for.
func pageParamsWithin(c *fiber.Ctx, fallback, ceiling, window int) (limit, offset int, err error) {
	if limit, err = pageLimit(c.Query("limit"), fallback, ceiling); err != nil {
		return 0, 0, err
	}
	return withinWindow(limit, pageOffset(c.QueryInt("offset", 0)), window)
}

// withinWindow refuses a page that reaches past window (see pageParamsWindowed).
func withinWindow(limit, offset, window int) (int, int, error) {
	if offset+limit > window {
		return 0, 0, fiber.NewError(fiber.StatusBadRequest, "pagination too deep")
	}
	return limit, offset, nil
}

// pageParams is pageParamsWindowed at the shared list caps. It returns an error where the
// old pageParams returned two values, so any call site left behind fails to compile rather
// than skipping the window.
func pageParams(c *fiber.Ctx) (limit, offset int, err error) {
	return pageParamsWindowed(c, defaultLimit, maxLimit)
}

// listResponseWithIgnored is the shared list envelope plus the query params the filter did
// not read and the facet values outside their closed vocabulary (values: see
// search.IgnoredValues; nil for an endpoint that builds no job filter). Each is omitted when
// empty: an always-present empty array is a field every reader learns to skip, including the
// one time it carries a warning.
func listResponseWithIgnored(c *fiber.Ctx, data any, total int64, limit, offset int, ignored []search.UnknownParam, values map[string][]string) error {
	return c.JSON(fiber.Map{"data": data, "meta": listMeta(total, limit, offset, ignored, values)})
}

// listMeta is listResponseWithIgnored's meta block, for a list endpoint that has one
// more thing of its own to say beside it.
func listMeta(total int64, limit, offset int, ignored []search.UnknownParam, values map[string][]string) fiber.Map {
	meta := fiber.Map{
		"total":  total,
		"limit":  limit,
		"offset": offset,
	}
	addIgnored(meta, ignored, values)
	return meta
}

// dataResponseWithIgnored is listResponseWithIgnored for the single-item
// endpoints: they answer a bare {"data": ...} with no meta at all, so a clean
// request keeps exactly that shape and the block appears only to carry a
// warning.
func dataResponseWithIgnored(c *fiber.Ctx, data any, ignored []search.UnknownParam, values map[string][]string) error {
	meta := fiber.Map{}
	addIgnored(meta, ignored, values)
	if len(meta) == 0 {
		return c.JSON(fiber.Map{"data": data})
	}
	return c.JSON(fiber.Map{"data": data, "meta": meta})
}

// addIgnored writes the two reports into a response meta, each only when it has
// something to say.
func addIgnored(meta fiber.Map, ignored []search.UnknownParam, values map[string][]string) {
	if len(ignored) > 0 {
		meta["ignored_params"] = ignored
	}
	if len(values) > 0 {
		meta["ignored_values"] = values
	}
}

// ignoredJobValues is search.IgnoredValues over this request's query, for the
// endpoints that build a job filter from it.
func ignoredJobValues(vals url.Values) map[string][]string {
	return search.IgnoredValues(vals)
}
