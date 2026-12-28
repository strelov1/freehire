package handler

import (
	"slices"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/search/search"
)

func privateSearchDBFacets(c *fiber.Ctx) error {
	if c.Context().QueryArgs().Has(minSkillMatchParam) {
		c.Set(fiber.HeaderCacheControl, privateCacheControl(true))
	}
	return c.Next()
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
