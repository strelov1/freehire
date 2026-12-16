package search

import (
	"net/url"
	"strings"
)

// HoursPerWeekMinParam and HoursPerWeekMaxParam bound the weekly working hours a posting
// states (jobview.Job.HoursPerWeekMin/Max). Together they ask for a range of hours, and a
// posting matches when the hours it states OVERLAP that range: `hours_per_week_min=10&
// hours_per_week_max=20` keeps a 20-hour role, a 15-25 one and an "up to 30" one, and drops
// a 40-hour role.
//
// Overlap, not containment, because a posting's range is what it offers: "15-25 hours"
// can be worked at 20, and an "up to 30 hours" ceiling can be worked at 10. Each param is
// one OR group (hoursGroups), so either may be sent alone. A posting stating no weekly
// figure has neither attribute and is dropped by either bound, like an unstated salary.
const (
	HoursPerWeekMinParam = "hours_per_week_min"
	HoursPerWeekMaxParam = "hours_per_week_max"
)

// The document attributes the two params read. They share their names with the params, but
// each param bounds the OPPOSITE end: a requested floor is met by the posting's ceiling.
const (
	hoursMinAttr = "hours_per_week_min"
	hoursMaxAttr = "hours_per_week_max"
)

// hoursGroups is the filter's groups for the two hours params, nil when neither is set or
// valid. A requested floor lo keeps postings whose ceiling reaches it, or that state only a
// floor of their own (open above). A requested ceiling hi keeps postings whose floor is
// within it, or that state only a ceiling (open below).
//
// An inverted pair (min above max) asks for an empty range, which no posting overlaps, so it
// matches nothing, as an inverted experience_years pair does. Read as two independent
// groups, a 15-50 posting would meet both and match an empty request.
func hoursGroups(v url.Values) [][]string {
	lo, loOK := hoursBound(v.Get(HoursPerWeekMinParam))
	hi, hiOK := hoursBound(v.Get(HoursPerWeekMaxParam))
	if loOK && hiOK && lo > hi {
		// A ceiling at least lo and at most hi < lo: no document meets both groups.
		return [][]string{{Gte(hoursMaxAttr, lo)}, {Lte(hoursMaxAttr, hi)}}
	}
	var groups [][]string
	if loOK {
		groups = append(groups, []string{
			Gte(hoursMaxAttr, lo),
			"(" + NotExists(hoursMaxAttr) + " AND " + Exists(hoursMinAttr) + ")",
		})
	}
	if hiOK {
		groups = append(groups, []string{
			Lte(hoursMinAttr, hi),
			"(" + NotExists(hoursMinAttr) + " AND " + Exists(hoursMaxAttr) + ")",
		})
	}
	return groups
}

// hoursBound reads one hours param: a non-negative integer. Anything else is dropped and
// named in meta.ignored_values (checkedScalars), never read as a bound.
func hoursBound(s string) (int, bool) {
	n, ok := atoiOK(strings.TrimSpace(s))
	return n, ok && n >= 0
}
