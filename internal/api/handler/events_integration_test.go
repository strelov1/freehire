//go:build integration

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
)

func TestEventsListDetailAndSitemap(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	ctx := context.Background()
	start := time.Now().Add(10 * 24 * time.Hour).Truncate(time.Second)
	for _, e := range []struct{ id, title, kind, country string }{
		{"1", "AI Hack Berlin", "hackathon", "de"},
		{"2", "GopherCon", "conference", "us"},
	} {
		if _, err := q.UpsertEvent(ctx, db.UpsertEventParams{
			Source: "test", ExternalID: e.id, Slug: "ev-" + e.id, Kind: e.kind, Title: e.title,
			URL: "https://example.com/" + e.id, StartsAt: pgtype.Timestamptz{Time: start, Valid: true},
			Format: "in_person", Country: e.country, Themes: []string{"ai"}, NormTitle: e.title, SourceRank: 10,
		}); err != nil {
			t.Fatal(err)
		}
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	mountEventsContract(app, &eventsHandlers{queries: q})

	get := func(path string, v any) int {
		t.Helper()
		resp, err := app.Test(httptest.NewRequestWithContext(ctx, "GET", "/api/v1"+path, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if v != nil && resp.StatusCode == http.StatusOK {
			if err := json.Unmarshal(b, v); err != nil {
				t.Fatalf("%s: %v: %s", path, err, b)
			}
		}
		return resp.StatusCode
	}

	var list struct {
		Data []struct {
			Slug  string `json:"slug"`
			Title string `json:"title"`
		} `json:"data"`
		Meta struct {
			Total         int64               `json:"total"`
			IgnoredParams []map[string]string `json:"ignored_params"`
			IgnoredValues map[string][]string `json:"ignored_values"`
		} `json:"meta"`
	}
	if code := get("/events?kind=hackathon&country=DE&q=berlin&nope=1", &list); code != 200 {
		t.Fatalf("list: %d", code)
	}
	if list.Meta.Total != 1 || len(list.Data) != 1 || list.Data[0].Slug != "ev-1" {
		t.Fatalf("list: %+v", list)
	}
	if len(list.Meta.IgnoredParams) != 1 || list.Meta.IgnoredParams[0]["param"] != "nope" {
		t.Errorf("ignored params: %+v", list.Meta.IgnoredParams)
	}
	if code := get("/events?format=space", &list); code != 200 || list.Meta.Total != 0 || len(list.Meta.IgnoredValues["format"]) != 1 {
		t.Errorf("unknown format: %d %+v", code, list.Meta)
	}

	var one struct {
		Data struct {
			Title    string  `json:"title"`
			EndsAt   *string `json:"ends_at"`
			ClosedAt *string `json:"closed_at"`
		} `json:"data"`
	}
	if code := get("/events/ev-2", &one); code != 200 || one.Data.Title != "GopherCon" || one.Data.EndsAt != nil {
		t.Errorf("detail: %d %+v", code, one)
	}
	if code := get("/events/missing", nil); code != 404 {
		t.Errorf("unknown slug: %d, want 404", code)
	}

	var sitemap struct {
		Data []struct {
			Slug string `json:"slug"`
		} `json:"data"`
	}
	if code := get("/events/sitemap", &sitemap); code != 200 || len(sitemap.Data) != 2 {
		t.Errorf("sitemap: %d %+v (the literal must not be read as a slug)", code, sitemap)
	}
}
