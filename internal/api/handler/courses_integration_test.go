//go:build integration

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
)

func TestCoursesListDetailSitemapAndSweep(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	ctx := context.Background()
	for _, c := range []db.UpsertCourseParams{
		{
			Source: "coursera", ExternalID: "1", Slug: "k8s", Title: "Kubernetes Basics",
			Provider: "University of California, Davis", URL: "https://example.com/1", Language: "en",
			Skills: []string{"kubernetes"}, Certifications: []string{"cka"},
		},
		{
			Source: "microsoft-learn", ExternalID: "2", Slug: "azure", Title: "Azure Architect",
			Provider: "Microsoft", URL: "https://example.com/2", Level: "advanced", Language: "es",
			DurationHours: pgtype.Float8{Float64: 1.5, Valid: true}, IsFree: pgtype.Bool{Bool: true, Valid: true},
			Skills: []string{"csharp", "machine-learning"}, Certifications: []string{},
		},
	} {
		if _, err := q.UpsertCourse(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	mountCoursesContract(app, &coursesHandlers{queries: q})

	type body struct {
		Data json.RawMessage `json:"data"`
		Meta struct {
			Total         int64               `json:"total"`
			IgnoredParams []map[string]string `json:"ignored_params"`
			IgnoredValues map[string][]string `json:"ignored_values"`
		} `json:"meta"`
	}
	get := func(path string) (int, body) {
		t.Helper()
		resp, err := app.Test(httptest.NewRequestWithContext(ctx, "GET", "/api/v1"+path, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out body
		if resp.StatusCode == http.StatusOK {
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatalf("%s: %v: %s", path, err, raw)
			}
		}
		return resp.StatusCode, out
	}
	slugs := func(b body) []string {
		var rows []struct {
			Slug string `json:"slug"`
		}
		if err := json.Unmarshal(b.Data, &rows); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r.Slug)
		}
		return out
	}

	for path, want := range map[string][]string{
		"/courses":                 {"azure", "k8s"},
		"/courses?q=kubernetes":    {"k8s"},
		"/courses?source=COURSERA": {"k8s"},
		"/courses?q=C%23":          {"azure"},
		"/courses?q=C%2B%2B":       {},
		// A skill of several words is found by its words and by its slug.
		"/courses?q=machine+learning": {"azure"},
		"/courses?q=machine-learning": {"azure"},
		"/courses?level=advanced":     {"azure"},
		"/courses?language=es":        {"azure"},
		"/courses?skill=kubernetes":   {"k8s"},
		"/courses?certification=cka":  {"k8s"},
		// Slugs are lowercase, however the address spells them.
		"/courses?skill=Kubernetes":  {"k8s"},
		"/courses?certification=CKA": {"k8s"},
		// Only the first 200 characters of q are read: the word past them does not narrow.
		"/courses?q=kubernetes" + strings.Repeat("+", 200) + "zzz": {"k8s"},
		"/courses?provider=Microsoft":                              {"azure"},
		"/courses?limit=1&offset=1":                                {"k8s"},
		"/courses?level=wizard":                                    {},
		"/courses/sitemap":                                         {"k8s", "azure"},
		"/courses/sitemap?offset=1":                                {"azure"},
		// A provider's own comma is part of its name, not a list.
		"/courses?provider=University+of+California%2C+Davis": {"k8s"},
	} {
		code, b := get(path)
		if code != 200 {
			t.Fatalf("%s: %d", path, code)
		}
		if got := slugs(b); !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	_, b := get("/courses?nope=1&level=wizard")
	if len(b.Meta.IgnoredParams) != 1 || len(b.Meta.IgnoredValues["level"]) != 1 {
		t.Errorf("meta: %+v", b.Meta)
	}
	code, b := get("/courses/azure")
	var one struct {
		DurationHours *float64        `json:"duration_hours"`
		IsFree        *bool           `json:"is_free"`
		ClosedAt      json.RawMessage `json:"closed_at"`
	}
	if err := json.Unmarshal(b.Data, &one); err != nil {
		t.Fatal(err)
	}
	if code != 200 || one.DurationHours == nil || *one.DurationHours != 1.5 || one.IsFree == nil || string(one.ClosedAt) != "null" {
		t.Errorf("detail: %d %s", code, b.Data)
	}
	if code, _ := get("/courses/missing"); code != 404 {
		t.Errorf("unknown slug: %d, want 404", code)
	}

	// The sweep closes only rows of the source not seen since the cutoff.
	closed, err := q.CloseUnseenCourses(ctx, db.CloseUnseenCoursesParams{
		Source: "coursera", SeenBefore: pgtype.Timestamptz{Time: time.Now().Add(time.Minute), Valid: true},
	})
	if err != nil || closed != 1 {
		t.Fatalf("sweep: %d %v", closed, err)
	}
	if n, err := q.CountOpenCourses(ctx, "coursera"); err != nil || n != 0 {
		t.Errorf("open after sweep: %d %v", n, err)
	}
	if _, b := get("/courses"); b.Meta.Total != 1 {
		t.Errorf("a closed course leaves the list: %+v", b.Meta)
	}
	if code, b := get("/courses/k8s"); code != 200 {
		t.Errorf("a closed course keeps its page: %d %s", code, b.Data)
	}
}

func TestCoursesSearchRanksTheTitle(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	// Written oldest first and listed newest first, so no order here comes from the ties.
	for i, c := range [][2]string{
		{"Deep Learning", "An introduction."},
		{"Practical Deep Learning with Python", "Projects."},
		{"Neural Networks", strings.Repeat("deep learning, ", 30)},
	} {
		id := strconv.Itoa(i)
		if _, err := q.UpsertCourse(context.Background(), db.UpsertCourseParams{
			Source: "coursera", ExternalID: id, Slug: "c" + id, Title: c[0], Summary: c[1],
			URL: "https://example.com", Skills: []string{}, Certifications: []string{},
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := q.ListCourses(context.Background(), db.ListCoursesParams{
		Providers: []string{}, Sources: []string{}, Languages: []string{}, Levels: []string{},
		Skills: []string{}, Certifications: []string{}, Q: "deep learning", Typed: "deep learning", Lim: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Slug)
	}
	if want := []string{"c0", "c1", "c2"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want the exact title, then a title with the words, then a mention", got)
	}
}

// A run re-reads the whole catalogue, so a course that did not change must cost no write of
// its row: only its sighting is renewed.
func TestCoursesUpsertWritesOnlyWhatChanged(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	ctx := context.Background()
	row := db.UpsertCourseParams{
		Source: "coursera", ExternalID: "1", Slug: "go", Title: "Go", URL: "https://example.com",
		Skills: []string{"go"}, Certifications: []string{},
	}
	upsert := func() bool {
		t.Helper()
		isNew, err := q.UpsertCourse(ctx, row)
		if err != nil {
			t.Fatal(err)
		}
		return isNew
	}
	state := func() (version string, seen time.Time, closed bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT c.xmin::text || c.xmax::text, s.last_seen_at, c.closed_at IS NOT NULL
			FROM courses c JOIN course_sightings s USING (source, external_id)`).Scan(&version, &seen, &closed); err != nil {
			t.Fatal(err)
		}
		return version, seen, closed
	}

	if !upsert() {
		t.Fatal("the first sighting is new")
	}
	version, seen, _ := state()
	if upsert() {
		t.Error("a re-sighting is not new")
	}
	again, seenAgain, _ := state()
	if again != version || !seenAgain.After(seen) {
		t.Errorf("unchanged: row %s -> %s, sighting %v -> %v", version, again, seen, seenAgain)
	}

	row.Title = "Go, renamed"
	upsert()
	if renamed, _, _ := state(); renamed == version {
		t.Error("a changed course is not written")
	}

	if _, err := q.CloseUnseenCourses(ctx, db.CloseUnseenCoursesParams{
		Source: "coursera", SeenBefore: pgtype.Timestamptz{Time: time.Now().Add(time.Minute), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	upsert()
	if _, _, closed := state(); closed {
		t.Error("a re-sighting of an unchanged course does not reopen it")
	}
}

func TestCoursesSearchFindsPunctuatedAndLongTitles(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	ctx := context.Background()
	long := strings.Repeat("architecture ", 17) + "fundamentals" // 233 characters
	// Written oldest first and listed newest first, so no order here comes from the ties.
	for i, c := range []struct {
		title, summary string
		skills         []string
	}{
		{"C# for Beginners", "", []string{"csharp"}},
		{"Modern C++ in Practice", "", []string{"cpp"}},
		{long, "", []string{}},
		{"Azure Architect", "Write C# and C++ services.", []string{"csharp", "cpp"}},
		{"C++17 Fundamentals", "", []string{}},
		{"学习C++", "", []string{}},
	} {
		id := strconv.Itoa(i)
		if _, err := q.UpsertCourse(ctx, db.UpsertCourseParams{
			Source: "coursera", ExternalID: id, Slug: "c" + id, Title: c.title, Summary: c.summary,
			URL: "https://example.com", Skills: c.skills, Certifications: []string{},
		}); err != nil {
			t.Fatal(err)
		}
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	mountCoursesContract(app, &coursesHandlers{queries: q})
	for query, want := range map[string][]string{
		"C#":  {"c0", "c3"},
		"C++": {"c1", "c3"},
		long:  {"c2"},
		// The query and the stored text spell these alike, wherever they stand.
		`"C++ services"`:     {"c3"},
		"C++17 Fundamentals": {"c4"},
		"C++: Practice":      {"c1"},
		// Letters of another alphabet right before the name.
		"学习C++": {"c5"},
	} {
		path := "/api/v1/courses?q=" + url.QueryEscape(query)
		resp, err := app.Test(httptest.NewRequestWithContext(ctx, "GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Data []struct {
				Slug string `json:"slug"`
			} `json:"data"`
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		var got []string
		for _, r := range body.Data {
			got = append(got, r.Slug)
		}
		if !slices.Equal(got, want) {
			t.Errorf("q=%.20q = %v, want %v", query, got, want)
		}
	}
}
