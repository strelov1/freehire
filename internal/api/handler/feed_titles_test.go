package handler

import (
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/identity/userprofile"
	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/search/search"
)

// Followed titles narrow the profile feed by title in place of the specializations, so it is
// retrieved by keyword: the match vector would ignore the text.
func TestFeed_FollowedTitlesSearchByTitle(t *testing.T) {
	fake := &fakeSearcher{res: search.SearchResult{Total: 1, Hits: []search.JobDocument{{ID: 1, Job: jobview.Job{PublicSlug: "po", Title: "Product Owner"}}}}}
	app, iss := feedApp(fake, feedProfile{p: userprofile.Profile{
		Specializations: []string{"product", "backend"},
		Titles:          []string{"Product Owner", "Product Manager"},
		Skills:          []string{"jira"},
		Seniorities:     []string{"senior"},
	}})
	status, body := deckGet(t, app, iss, "/api/v1/me/feed")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	if want := `title:"Product Owner" OR title:"Product Manager"`; fake.got.Query != want {
		t.Errorf("query = %q, want %q", fake.got.Query, want)
	}
	if len(fake.got.Vector) != 0 {
		t.Errorf("a title search must not be retrieved by the match vector: %#v", fake.got)
	}
	groups, _ := fake.got.Filter.([][]string)
	if !filterHas(groups, `enrichment.seniority = "senior"`) {
		t.Errorf("the other profile filters must still apply: %#v", fake.got.Filter)
	}
	for _, g := range groups {
		for _, clause := range g {
			if strings.Contains(clause, "category") {
				t.Errorf("titles replace the specializations, got %q", clause)
			}
		}
	}
}

// Without skills there is no match vector to rank by, so the title search is served newest
// first, which is the order the feed then reports.
func TestFeed_FollowedTitlesWithoutSkillsAreNewestFirst(t *testing.T) {
	fake := &fakeSearcher{res: search.SearchResult{Total: 1, Hits: []search.JobDocument{{ID: 1, Job: jobview.Job{PublicSlug: "po", Title: "Product Owner"}}}}}
	app, iss := feedApp(fake, feedProfile{p: userprofile.Profile{Titles: []string{"Product Owner"}}})
	status, body := deckGet(t, app, iss, "/api/v1/me/feed")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	if fake.got.Query != `title:"Product Owner"` || !slices.Equal(fake.got.Sort, []string{"created_at:desc"}) {
		t.Errorf("query = %q, sort = %v, want the title search newest first", fake.got.Query, fake.got.Sort)
	}
	if ranking := body["meta"].(map[string]any)["ranking"]; ranking != "date" {
		t.Errorf("ranking = %v, want date", ranking)
	}
}
