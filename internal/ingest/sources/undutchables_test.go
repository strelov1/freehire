package sources

import (
	"context"
	"slices"
	"testing"
)

// The fixtures are trimmed from live undutchables.nl responses fetched 2026-12-17: the vacancy
// sitemap cut to two vacancies, a withdrawn one and the listing page, and two pages cut to their
// JobPosting block. posting-unescaped.html keeps the site's defect verbatim: an HTML attribute
// inside the description string whose quotes are not escaped.

const (
	undutchablesValidURL     = "https://undutchables.nl/vacancies/office-manager-dutch-b2"
	undutchablesUnescapedURL = "https://undutchables.nl/vacancies/sales-manager-dutch"
	undutchablesWithdrawnURL = "https://undutchables.nl/vacancies/withdrawn-role"
	undutchablesEntityURL    = "https://undutchables.nl/vacancies/technical-customer-support-german-french"
)

func newUndutchablesFake(t *testing.T) *sitemapBoardFake {
	t.Helper()
	return &sitemapBoardFake{t: t, dir: "undutchables", files: map[string]string{
		undutchablesSitemapURL:   "sitemap.xml",
		undutchablesValidURL:     "posting-valid.html",
		undutchablesUnescapedURL: "posting-unescaped.html",
	}}
}

func fastUndutchables(f *sitemapBoardFake) undutchables {
	s := NewUndutchables(f).(undutchables)
	s.limiter = noWait{}
	return s
}

func TestUndutchablesID(t *testing.T) {
	for loc, want := range map[string]string{
		undutchablesValidURL:                                   "office-manager-dutch-b2",
		"https://undutchables.nl/vacancies":                    "",
		"https://undutchables.nl/vacancies/":                   "",
		"https://undutchables.nl/vacancies/a/b":                "",
		"https://undutchables.nl/vacancies/p2":                 "p2",
		"https://undutchables.nl/vacancies/x?page=2":           "",
		"https://undutchables.nl/search-results/x":             "",
		"https://www.undutchables.nl/vacancies/office-manager": "",
	} {
		if got := undutchablesID(loc); got != want {
			t.Errorf("undutchablesID(%q) = %q, want %q", loc, got, want)
		}
	}
}

func TestUndutchablesReadsBothPagesAndTheAgencyIsTheCompany(t *testing.T) {
	f := newUndutchablesFake(t)
	jobs, err := fastUndutchables(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (the withdrawn vacancy yields nothing): %+v", len(jobs), jobs)
	}
	byURL := map[string]*Job{}
	for i := range jobs {
		byURL[jobs[i].URL] = &jobs[i]
	}
	v, u := byURL[undutchablesValidURL], byURL[undutchablesUnescapedURL]
	if v == nil || u == nil {
		t.Fatalf("a vacancy is missing: %+v", jobs)
	}
	if v.Title != "Office Manager | Dutch B2" || v.Company != "Undutchables" || v.Location != "Amsterdam" || !slices.Equal(v.Countries, []string{"nl"}) {
		t.Errorf("valid page: %q / %q / %q / %v", v.Title, v.Company, v.Location, v.Countries)
	}
	if v.PostedAt == nil || v.PostedAt.Format("2006-01-02") != "2026-11-13" {
		t.Errorf("posted at = %v, want 2026-11-13 from the day-first 13-11-2026", v.PostedAt)
	}
	// The page the shared decoder rejects is recovered, with its attribute intact.
	if u.Title != "Sales Manager | Dutch" || u.Location != "Berlin" || !slices.Equal(u.Countries, []string{"de"}) || u.Description == "" {
		t.Errorf("unescaped page: %q / %q / %v / body %d", u.Title, u.Location, u.Countries, len(u.Description))
	}
	if u.PostedAt == nil || u.PostedAt.Format("2006-01-02") != "2026-07-13" {
		t.Errorf("posted at = %v, want 2026-07-13", u.PostedAt)
	}
	if v.ApplicationDeadline != nil {
		t.Errorf("deadline = %v, the site states none", v.ApplicationDeadline)
	}
}

func TestUndutchablesRepairEscapesOnlyTheDescription(t *testing.T) {
	raw := `{"@type":"JobPosting","title":"T","description":"<li data-x="a1">Hi \"there\"</li>",
	"datePosted":"01-02-2026"}`
	got, ok := undutchablesRepair([]byte(raw))
	if !ok {
		t.Fatal("not repaired")
	}
	want := `{"@type":"JobPosting","title":"T","description":"<li data-x=\"a1\">Hi \"there\"</li>",
	"datePosted":"01-02-2026"}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if _, ok := undutchablesRepair([]byte(`{"title":"x"}`)); ok {
		t.Error("repaired a block with no description")
	}
}

func TestUndutchablesIsBoardlessAndFullCatalog(t *testing.T) {
	s := NewUndutchables(newUndutchablesFake(t))
	if _, ok := s.(interface{ Boardless() }); !ok {
		t.Error("not boardless")
	}
	if !isFullCatalog(s) {
		t.Error("not fullCatalog")
	}
}

// The site entity-encodes an ampersand inside the JSON string ("German &amp; French").
func TestUndutchablesTitleIsUnescaped(t *testing.T) {
	f := newUndutchablesFake(t)
	f.files[undutchablesEntityURL] = "posting-entity.html"
	s := fastUndutchables(f)
	job, ok, err := s.detail(context.Background(), undutchablesEntityURL)
	if err != nil || !ok {
		t.Fatalf("detail: %v ok=%v", err, ok)
	}
	if job.Title != "Technical Customer Support | German & French" {
		t.Errorf("title = %q", job.Title)
	}
}
