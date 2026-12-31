package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/dict/skillvec"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/userprofile"
)

type fakeProfiles struct {
	profile userprofile.Profile
	err     error
}

func (f fakeProfiles) Get(context.Context, int64) (userprofile.Profile, error) {
	return f.profile, f.err
}

// matchSortApp mounts /jobs/search with the match-sort dependencies. userID 0 means
// an anonymous caller — the route is public, so no session is attached.
func matchSortApp(s searcher, userID int64, profiles profileReader) *fiber.App {
	h := &searchHandlers{search: s, userProfile: profiles}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	app.Get("/api/v1/jobs/search", func(c *fiber.Ctx) error {
		if userID != 0 {
			c.Locals(auth.LocalsUserID, userID)
		}
		return c.Next()
	}, newContract(contractHandlers{searchHandlers: h}))
	return app
}

func TestSearchSortMatch_SignedInCallerIsRankedByVector(t *testing.T) {
	fake := &fakeSearcher{}
	app := matchSortApp(fake, 7, fakeProfiles{profile: userprofile.Profile{Skills: []string{"go", "docker"}}})

	status, _ := doGet(t, app, "/api/v1/jobs/search?sort=match")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if len(fake.got.Vector) != skillvec.Dimensions {
		t.Errorf("vector width = %d, want %d", len(fake.got.Vector), skillvec.Dimensions)
	}
	if fake.got.Sort != nil {
		t.Errorf("sort = %v, want nil — an attribute sort silently overrides vector ranking", fake.got.Sort)
	}
}

func TestSearchSortMatch_AnonymousCallerGetsTheDefaultFeed(t *testing.T) {
	fake := &fakeSearcher{}
	app := matchSortApp(fake, 0, fakeProfiles{profile: userprofile.Profile{Skills: []string{"go"}}})

	status, _ := doGet(t, app, "/api/v1/jobs/search?sort=match")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200 — a shared link carrying sort=match must not break for a signed-out visitor", status)
	}
	if len(fake.got.Vector) != 0 {
		t.Errorf("anonymous request carried a vector of %d floats, want none", len(fake.got.Vector))
	}
	if !slices.Equal(fake.got.Sort, []string{"posted_at:desc"}) {
		t.Errorf("sort = %v, want the default freshest-first feed", fake.got.Sort)
	}
}

func TestSearchSortMatch_ProfileWithNoSkillsGetsTheDefaultFeed(t *testing.T) {
	fake := &fakeSearcher{}
	app := matchSortApp(fake, 7, fakeProfiles{profile: userprofile.Profile{}})

	status, _ := doGet(t, app, "/api/v1/jobs/search?sort=match")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if len(fake.got.Vector) != 0 {
		t.Error("a skill-less profile still produced a vector")
	}
	if !slices.Equal(fake.got.Sort, []string{"posted_at:desc"}) {
		t.Errorf("sort = %v, want the default feed", fake.got.Sort)
	}
}

func TestSearchSortMatch_MissingProfileGetsTheDefaultFeed(t *testing.T) {
	fake := &fakeSearcher{}
	app := matchSortApp(fake, 7, fakeProfiles{err: errors.New("no profile")})

	status, _ := doGet(t, app, "/api/v1/jobs/search?sort=match")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200 — a caller who never filled a profile is not an error", status)
	}
	if len(fake.got.Vector) != 0 {
		t.Error("a caller with no profile still produced a vector")
	}
}

func TestSearchSortMatch_UnrecognisedSkillsGetTheDefaultFeed(t *testing.T) {
	fake := &fakeSearcher{}
	app := matchSortApp(fake, 7, fakeProfiles{profile: userprofile.Profile{Skills: []string{"definitely-not-a-skill"}}})

	status, _ := doGet(t, app, "/api/v1/jobs/search?sort=match")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if len(fake.got.Vector) != 0 {
		t.Error("a profile of unrecognised skills still produced a vector")
	}
}

func TestSearchSortMatch_ComposesWithFacetFilters(t *testing.T) {
	fake := &fakeSearcher{}
	app := matchSortApp(fake, 7, fakeProfiles{profile: userprofile.Profile{Skills: []string{"go"}}})

	doGet(t, app, "/api/v1/jobs/search?sort=match&countries=DE&seniority=senior")

	if len(fake.got.Vector) == 0 {
		t.Error("the vector was dropped when facets were present")
	}
	if fake.got.Filter == nil {
		t.Error("the facet filter was dropped when the match sort was requested")
	}
}

// An attribute sort and the match sort are mutually exclusive; asking for an
// attribute must not also send a vector.
func TestSearchSortMatch_AnAttributeSortSendsNoVector(t *testing.T) {
	fake := &fakeSearcher{}
	app := matchSortApp(fake, 7, fakeProfiles{profile: userprofile.Profile{Skills: []string{"go"}}})

	doGet(t, app, "/api/v1/jobs/search?sort=posted_at&order=asc")

	if len(fake.got.Vector) != 0 {
		t.Error("an attribute sort still sent a vector")
	}
	if !slices.Equal(fake.got.Sort, []string{"posted_at:asc"}) {
		t.Errorf("sort = %v, want posted_at:asc", fake.got.Sort)
	}
}

func cacheControlOf(t *testing.T, app *fiber.App, target string) string {
	t.Helper()
	resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), fiber.MethodGet, target, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	return resp.Header.Get(fiber.HeaderCacheControl)
}

func TestSearchSortMatch_CacheControl(t *testing.T) {
	cases := []struct {
		name    string
		userID  int64
		profile userprofile.Profile
		want    string
	}{
		{"signed in with skills is ranked by their own vector", 7, userprofile.Profile{Skills: []string{"go", "docker"}}, "private, no-store"},
		{"anonymous gets the shared default feed", 0, userprofile.Profile{Skills: []string{"go"}}, ""},
		{"signed in without skills gets the shared default feed", 7, userprofile.Profile{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := matchSortApp(&fakeSearcher{}, tc.userID, fakeProfiles{profile: tc.profile})
			if got := cacheControlOf(t, app, "/api/v1/jobs/search?sort=match"); got != tc.want {
				t.Errorf("Cache-Control = %q, want %q", got, tc.want)
			}
		})
	}
}
