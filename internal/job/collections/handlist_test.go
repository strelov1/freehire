package collections

import (
	"testing"

	"github.com/strelov1/freehire/internal/dict/normalize"
)

// TestHandListSlugsAreCompanySlugStable guards the curated lists against the slug rule they
// silently depend on.
//
// Editorial collections match by exact slug against the catalogue, and the catalogue now keys
// companies by normalize.CompanySlug. An entry written in a spelling that rule would never
// produce — one still carrying a corporate form — matches nothing, and nothing says so: the
// collection just quietly holds fewer companies than it names.
//
// The test is that each entry is a fixed point of the rule. The embedded membership files
// are included because they are the same kind of list, only larger and easier to add to
// carelessly.
func TestHandListSlugsAreCompanySlugStable(t *testing.T) {
	lists := map[string][]string{
		"AICompanySlugs":     AICompanySlugs,
		"Mag7Slugs":          Mag7Slugs,
		"BigTechSlugs":       BigTechSlugs,
		"AINativeSlugs":      AINativeSlugs,
		"easternRootsData":   embeddedSlugList(t, easternRootsData),
		"indianRootsData":    embeddedSlugList(t, indianRootsData),
		"talentNetworksData": embeddedSlugList(t, talentNetworksData),
	}
	var checked int
	for name, slugs := range lists {
		for _, slug := range slugs {
			checked++
			if got := normalize.CompanySlug(slug); got != slug {
				t.Errorf("%s: %q is not what the slug rule produces (%q) — the catalogue keys "+
					"companies by normalize.CompanySlug, so this entry matches nothing",
					name, slug, got)
			}
		}
	}
	// A detector that has stopped seeing the lists passes for the same reason a clean list
	// does; count the population so the two are told apart.
	if checked < 100 {
		t.Errorf("checked only %d hand-list slugs, expected the curated lists to be far larger "+
			"— has a list been renamed out from under this test?", checked)
	}
}

// TestHandListCoversEmbeddedMembershipFiles pins which collections get their unmatched
// entries named in the import log. The rule was "Slugs != nil" until 2026-08-31, which
// read as "hand list" but excluded the embedded files — the two largest lists we author
// — so a typo in one matched nothing and reported nothing. A fetched dataset must stay
// out: it has thousands of unmatched names and would bury every hand list's few.
func TestHandListCoversEmbeddedMembershipFiles(t *testing.T) {
	want := map[string]bool{
		"bigtech":         true, // static Slugs
		"ai-native":       true, // static Slugs
		"eastern-roots":   true, // embedded file
		"indian-roots":    true, // embedded file
		"talent-networks": true, // embedded file
		"yc":              false,
		"unicorn":         false,
		"us-h1b-sponsor":  false,
	}
	for _, c := range All {
		expected, ok := want[c.Slug]
		if !ok {
			continue
		}
		if got := c.HandList(); got != expected {
			t.Errorf("%s: HandList() = %v, want %v", c.Slug, got, expected)
		}
		delete(want, c.Slug)
	}
	for slug := range want {
		t.Errorf("%q is no longer in the registry — this test has stopped covering it", slug)
	}
}

// embeddedSlugList parses an embedded membership file to its slugs. A parse failure is
// fatal rather than an empty list: the population floor above is summed across every list,
// so one file silently yielding nothing would still clear it on the others' entries.
func embeddedSlugList(t *testing.T, data []byte) []string {
	t.Helper()
	slugs, err := ParseSlugList(data)
	if err != nil {
		t.Fatalf("parse embedded membership file: %v", err)
	}
	return slugs
}

// TalentNetworks is the one slug other packages key on: the job sitemap and the
// search-ping query leave its postings out, and the job page marks them noindex. So it
// must name a live entry, rendered as an editorial theme from a list we author.
func TestTalentNetworks_IsALiveEditorialHandList(t *testing.T) {
	c, ok := Lookup(TalentNetworks)
	if !ok {
		t.Fatalf("%q is not in the registry", TalentNetworks)
	}
	if c.Kind != KindEditorial {
		t.Errorf("kind = %q, want %q", c.Kind, KindEditorial)
	}
	if !c.HandList() {
		t.Error("membership is not an embedded hand list")
	}
	if slugs := embeddedSlugList(t, talentNetworksData); len(slugs) == 0 {
		t.Error("embedded list names no company")
	}
}
