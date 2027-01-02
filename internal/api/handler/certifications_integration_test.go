//go:build integration

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

func TestCertificationsListDetailAndSitemap(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	ctx := context.Background()
	for _, c := range []struct {
		slug, name, issuer, category, level, phrase string
		jobs                                        *int64
	}{
		{"cka", "Certified Kubernetes Administrator", "CNCF", "devops", "professional", "CKA", new(int64(5))},
		{"cissp", "CISSP", "ISC2", "security", "expert", "CISSP", new(int64(50))},
		{"itil", "ITIL", "PeopleCert", "other", "", "", nil},
		{"comptia-a-plus", "CompTIA A+", "CompTIA", "other", "", "220-1101", new(int64(1))},
		{"cia", "Certified Internal Auditor (CIA)", "IIA", "other", "", "", new(int64(1))},
		{"cc", "ISC2 Certified in Cybersecurity (CC)", "ISC2", "other", "", "", new(int64(1))},
		{"ccna", "Cisco Certified Network Associate (CCNA)", "Cisco", "other", "", "", new(int64(90))},
	} {
		row, err := q.UpsertCertification(ctx, db.UpsertCertificationParams{
			Source: "test", ExternalID: c.slug, Slug: c.slug, Name: c.name, Issuer: c.issuer,
			Category: c.category, Level: c.level, URL: "https://example.com/" + c.slug,
			Skills: []string{"kubernetes"}, SearchPhrase: c.phrase,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.SetCertificationJobCount(ctx, db.SetCertificationJobCountParams{ID: row.ID, JobCount: pgconv.Int8(c.jobs)}); err != nil {
			t.Fatal(err)
		}
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	mountCertificationsContract(app, &certHandlers{queries: q})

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

	type list struct {
		Data []struct {
			Slug     string `json:"slug"`
			JobCount *int64 `json:"job_count"`
		} `json:"data"`
		Meta struct {
			Total         int64               `json:"total"`
			IgnoredParams []map[string]string `json:"ignored_params"`
			IgnoredValues map[string][]string `json:"ignored_values"`
		} `json:"meta"`
		Issuers []struct {
			Name           string `json:"name"`
			Certifications int64  `json:"certifications"`
		} `json:"issuers"`
	}
	slugs := func(l list) []string {
		out := []string{}
		for _, d := range l.Data {
			out = append(out, d.Slug)
		}
		return out
	}
	for path, want := range map[string][]string{
		// demand, then name; uncounted last
		"/certifications":                                 {"ccna", "cissp", "cka", "cia", "comptia-a-plus", "cc", "itil"},
		"/certifications?sort=name":                       {"cia", "cka", "ccna", "cissp", "comptia-a-plus", "cc", "itil"},
		"/certifications?issuer=isc2":                     {"cissp", "cc"},
		"/certifications?category=devops":                 {"cka"},
		"/certifications?level=expert&level=professional": {"cissp", "cka"},
		"/certifications?q=administrator":                 {"cka"},
		// A "+" is part of the name, an exam code and a half-typed word find their programme.
		"/certifications?q=A%2B":         {"comptia-a-plus"},
		"/certifications?q=A%2B+CompTIA": {"comptia-a-plus"},
		"/certifications?q=220-1101":     {"comptia-a-plus"},
		"/certifications?q=Kubern":       {"cka"},
		// Only from the start of a word: "Associate" does not hold "CIA". The whole word
		// comes before a longer one it begins, whatever the demand.
		"/certifications?q=CIA":    {"cia"},
		"/certifications?q=CC":     {"cc", "ccna"},
		"/certifications?q=%25%25": {},
		// A name that holds the words comes before a bigger one that only mentions them.
		"/certifications?q=kubernetes": {"cka", "ccna", "cissp", "cia", "comptia-a-plus", "cc", "itil"},
	} {
		var got list
		if code := get(path, &got); code != 200 || !slices.Equal(slugs(got), want) || got.Meta.Total != int64(len(want)) {
			t.Errorf("%s: %d %v total=%d, want %v", path, code, slugs(got), got.Meta.Total, want)
		}
		if len(got.Issuers) != 6 {
			t.Errorf("%s: issuers %+v (the filter's options do not narrow with it)", path, got.Issuers)
		}
	}
	var odd list
	if code := get("/certifications?category=space&nope=1", &odd); code != 200 || odd.Meta.Total != 0 ||
		len(odd.Meta.IgnoredValues["category"]) != 1 || len(odd.Meta.IgnoredParams) != 1 {
		t.Errorf("unknown values: %d %+v", code, odd.Meta)
	}

	var one struct {
		Data struct {
			Name     string          `json:"name"`
			JobCount json.RawMessage `json:"job_count"`
			Level    *string         `json:"level"`
		} `json:"data"`
	}
	if code := get("/certifications/itil", &one); code != 200 || string(one.Data.JobCount) != "null" || one.Data.Level != nil {
		t.Errorf("detail: %d %+v", code, one)
	}
	if code := get("/certifications/missing", nil); code != 404 {
		t.Errorf("unknown slug: %d, want 404", code)
	}

	var sitemap struct {
		Data []struct {
			Slug string `json:"slug"`
		} `json:"data"`
	}
	if code := get("/certifications/sitemap", &sitemap); code != 200 || len(sitemap.Data) != 7 {
		t.Errorf("sitemap: %d %+v (the literal must not be read as a slug)", code, sitemap)
	}
}
