// Package stringset holds small helpers for string sets and string lists.
//
// To list a set, use slices.Sorted(maps.Keys(set)): it is nil for an empty set, so an absent
// facet omits cleanly (and matches a text[] column's '{}' default).
package stringset

import "strings"

// Of returns the set of items.
func Of(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

// ContainsAny reports whether s contains any of subs.
func ContainsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
