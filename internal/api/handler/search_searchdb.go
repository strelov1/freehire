package handler

import (
	"slices"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/search/search"
)

// Link imports always enqueue the job in PostgreSQL. Leave indexing to the
// active drain when the API reads a separate SearchDB catalogue.
func (cfg *Config) importIndex() *search.Client {
	if search.SearchDBEnabled() {
		return nil
	}
	return cfg.Search
}

func searchDBFacetAuth(optional fiber.Handler) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if minSkillMatchPercent(queryValues(c)) == 0 {
			return c.Next()
		}
		c.Set(fiber.HeaderCacheControl, privateCacheControl(true))
		return optional(c)
	}
}

// The bridge treats these standalone conjuncts as request options. Use the
// filter builders so values cannot introduce a new clause or change grouping.
func withSearchDBMatch(filter any, match *skillMatchFilter) any {
	if match == nil {
		return filter
	}
	held := make([]string, 0, len(match.held))
	for _, slug := range match.held {
		// The CSV delimiter is not part of any indexed job skill slug.
		if slug != "" && !strings.ContainsRune(slug, ',') {
			held = append(held, strings.ToLower(slug))
		}
	}
	slices.Sort(held)
	filter = withFilterGroup(filter, "__searchdb_min_match = "+strconv.Itoa(match.percent))
	return withFilterGroup(filter, search.Eq("__searchdb_skills", strings.Join(slices.Compact(held), ",")))
}

func withSearchDBFacetOptions(filter any, fields []string, prefix bool, match *skillMatchFilter) any {
	if len(fields) > 0 {
		filter = withFilterGroup(filter, search.Eq("__searchdb_fields", strings.Join(fields, ",")))
	}
	if prefix {
		filter = withFilterGroup(filter, search.EqBool("__searchdb_prefix", true))
	}
	return withSearchDBMatch(filter, match)
}
